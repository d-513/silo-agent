// Package setup is the Bot offering its owner something to add. An offer is
// a card in the thread, like an artifact's, saying what it is, why the Bot
// suggests it and what it filled in. The owner opens Silo's own add form
// with those values filled in and submits it themselves, so the press is
// their consent and no approval is asked. They can also say not now; either
// way the Bot is told in that chat and carries on.
//
// What may be offered is a registry (Offering): the domain that owns a thing
// registers its kind and decides what a target is and which values a Bot may
// fill in. This package owns only what every offer shares.
//
// What keeps a misled Bot from using an offer to point Silo somewhere: for a
// catalog entry (a library connector, a channel, a drive) it fills in the
// form's own options and declared plain fields, never a secret or an
// address; and where it proposes the address itself (a custom connector) the
// card and the form show the owner exactly that, and no secret is filled in.
package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/access"
	"silo.agent/internal/app/chats"
	"silo.agent/internal/app/host"
	"silo.agent/internal/app/run"
	"silo.agent/internal/app/toolarg"
	"silo.agent/internal/db"
	"silo.agent/internal/ids"
	"silo.agent/internal/security"
	"silo.agent/internal/textx"
)

// Kind is the run event that shows an offer in a thread (body = its id);
// StateKind is the transient one its viewers get when the owner answers it.
const (
	Kind      = "setup_offer"
	StateKind = "setup_state"
)

// The kinds of thing an offer adds.
const (
	Connector = "connector"
	Channel   = "channel"
	Drive     = "drive"
)

// An offer's status.
const (
	Open    = "open"
	Done    = "done"
	Skipped = "skipped"
)

const (
	valueMax = 200
	whyMax   = 300
	// keep is how many offers a Bot keeps; older answered ones go.
	keep = 200
)

// Host is what the setup domain needs from the App.
type Host interface {
	host.Authorizer
	host.Runs
	host.Emitter
	run.Engine
}

// Service owns setup offers: the tool, the thread's view of them and the
// owner's answer.
type Service struct {
	db    *gorm.DB
	host  Host
	kinds []Offering
}

func New(gdb *gorm.DB, h Host) *Service { return &Service{db: gdb, host: h} }

// Offering is one kind of thing a Bot may offer its owner to add. The domain
// that owns the thing registers it (Service.Offer), so this package knows no
// connector, channel or drive: only how an offer is shown, answered and told.
type Offering struct {
	// Kind is the offer's kind, as the tool and the card name it.
	Kind string
	// Target says what a target of this kind is, for the tool's schema.
	Target string
	// Rule, when set, is a bot.<Rule> action an offer of this kind is also
	// gated by: for a kind an owner may want a Bot never to propose.
	Rule string
	// Resolve checks a target and the values the Bot filled in against what
	// the owner's form may be opened with, for this Bot. It answers the name
	// the card shows and the values kept; a value that may not be filled in
	// is an error that says so (Fill), never dropped silently.
	Resolve func(bot *db.Bot, target string, raw map[string]any) (label string, values map[string]string, err error)
}

// Offer registers a kind. The order of registration is the order the tool
// lists them in.
func (s *Service) Offer(o Offering) {
	s.kinds = append(s.kinds, o)
}

// Kinds are the registered kinds, for the tool's schema.
func (s *Service) Kinds() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.kinds))
	for _, k := range s.kinds {
		out = append(out, k.Kind)
	}
	return out
}

func (s *Service) offering(kind string) (Offering, error) {
	for _, k := range s.kinds {
		if k.Kind == kind {
			return k, nil
		}
	}
	return Offering{}, fmt.Errorf("kind is one of: %s", strings.Join(s.Kinds(), ", "))
}

// AnyText, IsBool and OneOf are checks for Fill.
func AnyText(string) bool  { return true }
func IsBool(v string) bool { return v == "true" || v == "false" }
func OneOf(vals ...string) func(string) bool {
	return func(v string) bool {
		for _, x := range vals {
			if v == x {
				return true
			}
		}
		return false
	}
}

// addressy are field keys that name where to connect: never filled in.
var addressy = []string{"url", "host", "server", "port", "endpoint", "domain", "address_book", "base"}

// AddressField says a form field names where to connect. A Bot never fills
// one in on a catalog entry: that is how a misled Bot would point it
// somewhere.
func AddressField(key string) bool {
	k := strings.ToLower(key)
	for _, a := range addressy {
		if strings.Contains(k, a) {
			return true
		}
	}
	return false
}

// Fill keeps the values a Bot may fill in: allowed answers a key's check, or
// false for a key that is not the Bot's to fill (a secret, an address,
// nothing the form has). Any such key is an error naming it.
func Fill(raw map[string]any, allowed func(key string) (check func(string) bool, ok bool)) (map[string]string, error) {
	values := map[string]string{}
	var dropped []string
	for k, v := range raw {
		val := strings.TrimSpace(fmt.Sprint(v))
		if b, ok := v.(bool); ok {
			val = fmt.Sprint(b)
		}
		if val == "" {
			continue
		}
		check, ok := allowed(k)
		if !ok {
			dropped = append(dropped, k)
			continue
		}
		if check != nil && !check(val) {
			return nil, fmt.Errorf("%s cannot be %q", k, val)
		}
		values[k] = textx.ClipRunes(val, valueMax)
	}
	if len(dropped) > 0 {
		sort.Strings(dropped)
		return nil, fmt.Errorf("these cannot be filled in: %s (secrets and addresses never are; the owner types them)", strings.Join(dropped, ", "))
	}
	return values, nil
}

// Tool is offer_setup. In a web chat the offer is a card there; the turn
// goes on, so the Bot can say what it offers. From an automation or a channel it goes
// to the main chat when the Bot may write there unasked.
func (s *Service) Tool(ctx context.Context, bot *db.Bot, runID string, args map[string]any) (string, error) {
	kind := strings.TrimSpace(toolarg.Str(args, "kind"))
	target := strings.TrimSpace(toolarg.Str(args, "target"))
	off, err := s.offering(kind)
	if err != nil {
		return "", err
	}
	if target == "" {
		return "", fmt.Errorf("target required: %s", off.Target)
	}
	raw, _ := args["options"].(map[string]any)
	label, values, err := off.Resolve(bot, target, raw)
	if err != nil {
		return "", err
	}
	if off.Rule != "" {
		argsJSON, _ := json.Marshal(args)
		if _, err := s.host.AuthorizeAction(ctx, bot, runID, security.Bot, off.Rule, string(argsJSON), ""); err != nil {
			return "", err
		}
	}
	vals, _ := json.Marshal(values)
	o := db.SetupOffer{
		ID: ids.New(), BotID: bot.ID, RunID: runID, Kind: kind, Target: target, Label: label,
		Why: textx.ClipRunes(strings.TrimSpace(toolarg.Str(args, "why")), whyMax), ValuesJSON: string(vals), Status: Open,
	}
	write := func(ch *db.Chat) error {
		now := time.Now()
		o.ChatID, o.CreatedAt, o.UpdatedAt = ch.ID, now, now
		return s.db.Create(&o).Error
	}
	var ch db.Chat
	if chatID := s.host.ChatOfRun(runID); chatID != "" {
		s.db.Where("id = ?", chatID).Limit(1).Find(&ch)
	}
	if chats.Web(&ch) {
		if err := write(&ch); err != nil {
			return "", err
		}
		s.host.Emit(bot.ID, ch.ID, runID, Kind, o.ID, "")
	} else {
		// From an automation or a channel: the main chat, when the Bot may
		// write there unasked and nothing runs there.
		_, err := s.host.Place(run.Placement{BotID: bot.ID, Proactive: true, Write: func(main *db.Chat) (*db.RunEvent, error) {
			if err := write(main); err != nil {
				return nil, err
			}
			return chats.Put(s.db, main, "setup", db.RunEvent{Kind: Kind, Body: o.ID})
		}})
		if errors.Is(err, run.ErrNotMain) {
			return "", errors.New("an offer is shown in a chat; from here, tell the owner with feed or ask_owner and offer it when they are in a chat")
		}
		if err != nil {
			return "", err
		}
	}
	s.trim(bot.ID)
	out, _ := json.Marshal(map[string]any{
		"offered": label, "id": o.ID, "filled_in": values,
		"note": "shown as a card; the owner answers on it",
	})
	return string(out), nil
}

func (s *Service) trim(botID string) {
	s.db.Where("bot_id = ? AND status <> ? AND id NOT IN (?)", botID, Open,
		s.db.Model(&db.SetupOffer{}).Select("id").Where("bot_id = ?", botID).Order("created_at desc").Limit(keep),
	).Delete(&db.SetupOffer{})
}

// Proto is an offer as a thread shows it, nil when it is gone.
func (s *Service) Proto(id string) *v1.SetupOffer {
	if id == "" {
		return nil
	}
	var o db.SetupOffer
	if s.db.Where("id = ?", id).Limit(1).Find(&o); o.ID == "" {
		return nil
	}
	return proto(&o)
}

func proto(o *db.SetupOffer) *v1.SetupOffer {
	values := map[string]string{}
	_ = json.Unmarshal([]byte(o.ValuesJSON), &values)
	return &v1.SetupOffer{
		Id: o.ID, Kind: o.Kind, Target: o.Target, Label: o.Label, Why: o.Why, Options: values,
		Status: o.Status, ChatId: o.ChatID, CreatedAt: o.CreatedAt.Format(time.RFC3339),
	}
}

// ResolveSetupOffer records what the owner did with an offer (with rest,
// with every other open offer of the same turn too) and tells the Bot in its
// chat. Something set up is told at once, since the Bot can use it now; a
// "not now" waits until the turn's other offers are answered, so skipping a
// few is one message, not one each: "I set up **Email**. Not now for
// **Calendar**, **Telegram**."
func (s *Service) ResolveSetupOffer(ctx context.Context, req *connect.Request[v1.ResolveSetupOfferRequest]) (*connect.Response[v1.SetupOffer], error) {
	o, err := access.Row[db.SetupOffer](ctx, s.db, req.Msg.GetBotId(), req.Msg.GetId(), "setup offer", access.Use)
	if err != nil {
		return nil, err
	}
	outcome := req.Msg.GetOutcome()
	if outcome != Done && outcome != Skipped {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("outcome is done or skipped"))
	}
	if o.Status != Open {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this offer is answered already"))
	}
	now := time.Now()
	res := s.db.Model(&db.SetupOffer{}).Where("id = ? AND status = ?", o.ID, Open).Updates(map[string]any{"status": outcome, "updated_at": now})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this offer is answered already"))
	}
	o.Status, o.UpdatedAt = outcome, now
	changed := []*db.SetupOffer{o}
	var rest []db.SetupOffer
	s.db.Where("bot_id = ? AND chat_id = ? AND run_id = ? AND status = ? AND id <> ?", o.BotID, o.ChatID, o.RunID, Open, o.ID).Order("created_at").Find(&rest)
	if req.Msg.GetRest() && len(rest) > 0 {
		restIDs := make([]string, len(rest))
		for i := range rest {
			restIDs[i] = rest[i].ID
			rest[i].Status, rest[i].UpdatedAt = Skipped, now
			changed = append(changed, &rest[i])
		}
		s.db.Model(&db.SetupOffer{}).Where("id IN ? AND status = ?", restIDs, Open).Updates(map[string]any{"status": Skipped, "updated_at": now})
		rest = nil
	}
	for _, c := range changed {
		s.host.Publish(c.BotID, &v1.RunEvent{ChatId: c.ChatID, Kind: StateKind, Body: c.ID, SetupOffer: proto(c)})
	}
	if outcome == Done || len(rest) == 0 {
		// The answer is recorded either way; one the Bot could not be told
		// now is told by Sweep.
		if err := s.tell(o, rest); err != nil {
			log.Printf("setup: tell bot=%s chat=%s: %v; trying again later", o.BotID, o.ChatID, err)
		}
	}
	return connect.NewResponse(proto(o)), nil
}

// Tick is how often Sweep runs; tellWithin is how long an answer the Bot
// could not be told is tried again.
const (
	Tick       = time.Minute
	tellWithin = 24 * time.Hour
)

// Sweep tells the Bot about answers it has not heard of because telling it
// failed when they were given (the Bot was suspended, the run could not
// start), by the same rule as an answer: a setup at once, a "not now" once
// the turn has no open offer left.
func (s *Service) Sweep(now time.Time) {
	var untold []db.SetupOffer
	s.db.Where("status <> ? AND NOT told AND updated_at > ?", Open, now.Add(-tellWithin)).Order("updated_at").Limit(50).Find(&untold)
	seen := map[string]bool{}
	for i := range untold {
		o := &untold[i]
		key := o.BotID + "\x00" + o.ChatID + "\x00" + o.RunID
		if seen[key] {
			continue
		}
		seen[key] = true
		var open []db.SetupOffer
		s.db.Where("bot_id = ? AND chat_id = ? AND run_id = ? AND status = ?", o.BotID, o.ChatID, o.RunID, Open).Order("created_at").Find(&open)
		if len(open) > 0 {
			var done int64
			s.db.Model(&db.SetupOffer{}).Where("bot_id = ? AND chat_id = ? AND run_id = ? AND status = ? AND NOT told", o.BotID, o.ChatID, o.RunID, Done).Count(&done)
			if done == 0 {
				continue // a "not now" waits for the turn's other offers
			}
		}
		if err := s.tell(o, open); err != nil {
			log.Printf("setup: tell bot=%s chat=%s: %v", o.BotID, o.ChatID, err)
		}
	}
}

// tell gives the Bot, in one message, what the owner did with the offers of
// o's turn it has not heard about yet, naming those still open. The offers
// are claimed as told in one statement, so two answers at once never tell
// the Bot the same thing twice; a message that cannot be delivered leaves
// them untold.
func (s *Service) tell(o *db.SetupOffer, open []db.SetupOffer) error {
	var news []db.SetupOffer
	s.db.Model(&news).Clauses(clause.Returning{}).
		Where("bot_id = ? AND chat_id = ? AND run_id = ? AND status <> ? AND NOT told", o.BotID, o.ChatID, o.RunID, Open).
		Update("told", true)
	if len(news) == 0 {
		return nil
	}
	sort.Slice(news, func(i, j int) bool { return news[i].CreatedAt.Before(news[j].CreatedAt) })
	var done, skipped, still []string
	ids := make([]string, 0, len(news))
	for _, n := range news {
		ids = append(ids, n.ID)
		if n.Status == Done {
			done = append(done, "**"+n.Label+"**")
		} else {
			skipped = append(skipped, "**"+n.Label+"**")
		}
	}
	for _, n := range open {
		still = append(still, "**"+n.Label+"**")
	}
	var parts []string
	if len(done) > 0 {
		parts = append(parts, "I set up "+andList(done)+".")
	}
	if len(skipped) > 0 {
		parts = append(parts, "Not now for "+strings.Join(skipped, ", ")+".")
	}
	if len(still) > 0 {
		parts = append(parts, "Still open: "+strings.Join(still, ", ")+".")
	}
	if _, err := s.host.StartOrInject(o.BotID, o.ChatID, strings.Join(parts, " "), run.Extra{}, nil); err != nil {
		s.db.Model(&db.SetupOffer{}).Where("id IN ?", ids).Update("told", false)
		return err
	}
	return nil
}

func andList(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// DropChat deletes the offers shown in a deleted chat: there is nowhere to
// tell the Bot what became of them.
func (s *Service) DropChat(chatID string) {
	s.db.Where("chat_id = ?", chatID).Delete(&db.SetupOffer{})
}

// Drop deletes a Bot's offers.
func (s *Service) Drop(botID string) {
	s.db.Where("bot_id = ?", botID).Delete(&db.SetupOffer{})
}
