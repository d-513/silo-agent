package email

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"

	"silo.agent/internal/builtin"
)

const (
	dialTimeout = 30 * time.Second
	// opTimeout bounds one whole connection (login through logout): a server
	// that stops answering must not hang the tool call forever.
	opTimeout = 90 * time.Second
	// logoutWait is how long close waits for the server's goodbye.
	logoutWait = 5 * time.Second
)

// mailbox is one logged-in IMAP connection. It closes itself if the call's
// context ends, which unblocks any command waiting on the server.
type mailbox struct {
	*imapclient.Client
	ctx    context.Context
	cancel context.CancelFunc
	stop   func() bool
}

// wrap names a deadline overrun instead of the "closed connection" it causes.
func (m *mailbox) wrap(err error) error {
	if errors.Is(m.ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("mail server did not answer within %s", opTimeout)
	}
	return err
}

func dialIMAP(ctx context.Context, s settings) (*mailbox, error) {
	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	conn, err := s.net.Dialer(dialTimeout).DialContext(ctx, "tcp", s.imapAddr)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("IMAP connect: %w", err)
	}
	// Subjects and names in a message list arrive MIME-encoded in the
	// sender's charset; Go's own decoder reads only UTF-8 and Latin-1 and
	// hands anything else (iso-8859-2, windows-1250) back as it came.
	opts := &imapclient.Options{WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}
	var c *imapclient.Client
	switch s.imapSec {
	case secTLS:
		c = imapclient.New(tls.Client(conn, &tls.Config{ServerName: s.imapHost}), opts)
	case secStartTLS:
		opts.TLSConfig = &tls.Config{ServerName: s.imapHost}
		c, err = imapclient.NewStartTLS(conn, opts)
		if err != nil {
			conn.Close()
			cancel()
			return nil, fmt.Errorf("IMAP STARTTLS: %w", err)
		}
	default:
		c = imapclient.New(conn, opts)
	}
	m := &mailbox{Client: c, ctx: ctx, cancel: cancel}
	m.stop = context.AfterFunc(ctx, func() { c.Close() })
	if err := c.WaitGreeting(); err != nil {
		m.close()
		return nil, fmt.Errorf("IMAP connect: %w", err)
	}
	if err := c.Login(s.username, s.password).Wait(); err != nil {
		m.close()
		return nil, fmt.Errorf("IMAP login failed: %w", err)
	}
	return m, nil
}

func (m *mailbox) close() {
	done := make(chan struct{})
	go func() {
		_ = m.Logout().Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(logoutWait):
	}
	_ = m.Close()
	m.stop()
	m.cancel()
}

// open resolves the config, logs in, and (when folder is set) selects it.
func open(ctx context.Context, cfg builtin.Config, folder string, readOnly bool) (*mailbox, settings, error) {
	s, err := resolve(cfg)
	if err != nil {
		return nil, s, err
	}
	m, err := dialIMAP(ctx, s)
	if err != nil {
		return nil, s, err
	}
	if folder != "" {
		if _, err := m.Select(folder, &imap.SelectOptions{ReadOnly: readOnly}).Wait(); err != nil {
			m.close()
			return nil, s, fmt.Errorf("open folder %q: %w", folder, err)
		}
	}
	return m, s, nil
}

func folderOf(f string) string {
	if strings.TrimSpace(f) == "" {
		return "INBOX"
	}
	return strings.TrimSpace(f)
}

func decode(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("invalid args: %w", err)
	}
	return nil
}

// --- list_folders ---

type folderInfo struct {
	Name   string `json:"name"`
	Role   string `json:"role,omitempty"`
	Unseen uint32 `json:"unseen"`
	Total  uint32 `json:"total"`
}

func listFolders(ctx context.Context, _ builtin.Env, cfg builtin.Config, _ json.RawMessage) (any, error) {
	m, _, err := open(ctx, cfg, "", true)
	if err != nil {
		return nil, err
	}
	defer m.close()
	list, err := m.folders()
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", m.wrap(err))
	}
	role := rolesOf(list)
	out := []folderInfo{}
	for _, l := range list {
		if hasAttr(l.Attrs, imap.MailboxAttrNoSelect) || hasAttr(l.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}
		f := folderInfo{Name: l.Mailbox, Role: role[l.Mailbox]}
		if st, err := m.Status(l.Mailbox, &imap.StatusOptions{NumMessages: true, NumUnseen: true}).Wait(); err == nil {
			if st.NumMessages != nil {
				f.Total = *st.NumMessages
			}
			if st.NumUnseen != nil {
				f.Unseen = *st.NumUnseen
			}
		}
		out = append(out, f)
	}
	return map[string]any{"folders": out}, nil
}

// folders lists every mailbox. The special-use attributes (which folder is
// Sent, Trash, …) are asked for only of a server that takes the extended LIST
// (LIST-EXTENDED, or IMAP4rev2): any other answers it "BAD Parse Error"
// (iCloud), and one that has SPECIAL-USE alone puts the attributes in a plain
// LIST's answer unasked. A server that refuses the extended form after
// offering it is asked the plain way too.
func (m *mailbox) folders() ([]*imap.ListData, error) {
	if m.Caps().Has(imap.CapListExtended) {
		if list, err := m.List("", "*", &imap.ListOptions{ReturnSpecialUse: true}).Collect(); err == nil {
			return list, nil
		}
	}
	return m.List("", "*", nil).Collect()
}

const (
	roleInbox   = "inbox"
	roleSent    = "sent"
	roleTrash   = "trash"
	roleDrafts  = "drafts"
	roleJunk    = "junk"
	roleArchive = "archive"
)

var roles = map[imap.MailboxAttr]string{
	imap.MailboxAttrSent: roleSent, imap.MailboxAttrTrash: roleTrash, imap.MailboxAttrDrafts: roleDrafts,
	imap.MailboxAttrJunk: roleJunk, imap.MailboxAttrArchive: roleArchive, imap.MailboxAttrAll: "all",
	imap.MailboxAttrFlagged: "flagged",
}

// usual are the names a role's folder goes by on a server that marks none
// (iCloud has Sent Messages and Deleted Messages), in the order tried.
var usual = []struct {
	role  string
	names []string
}{
	{roleSent, []string{"Sent", "Sent Items", "Sent Messages", "Sent Mail"}},
	{roleTrash, []string{"Trash", "Deleted Items", "Deleted Messages", "Bin"}},
	{roleDrafts, []string{"Drafts"}},
	{roleJunk, []string{"Junk", "Spam", "Junk E-mail", "Bulk Mail"}},
	{roleArchive, []string{"Archive"}},
}

// rolesOf says which folder has which role, by folder name: what the server
// marks, and for a role it marks nowhere, the folder with a usual name for
// it, at the top or directly under INBOX.
func rolesOf(list []*imap.ListData) map[string]string {
	out := map[string]string{}
	marked := map[string]bool{}
	for _, l := range list {
		if strings.EqualFold(l.Mailbox, "INBOX") {
			out[l.Mailbox] = roleInbox
			continue
		}
		for _, a := range l.Attrs {
			for attr, r := range roles {
				if strings.EqualFold(string(a), string(attr)) && out[l.Mailbox] == "" {
					out[l.Mailbox], marked[r] = r, true
				}
			}
		}
	}
	for _, u := range usual {
		if marked[u.role] {
			continue
		}
		func() {
			for _, name := range u.names {
				for _, l := range list {
					under := "INBOX" + string(l.Delim) + name
					if out[l.Mailbox] == "" && (strings.EqualFold(l.Mailbox, name) || (l.Delim != 0 && strings.EqualFold(l.Mailbox, under))) {
						out[l.Mailbox] = u.role
						return
					}
				}
			}
		}()
	}
	return out
}

func hasAttr(attrs []imap.MailboxAttr, want imap.MailboxAttr) bool {
	for _, a := range attrs {
		if strings.EqualFold(string(a), string(want)) {
			return true
		}
	}
	return false
}

// findRole returns the folder with a role (rolesOf), "" when there is none
// or the folders could not be listed.
func (m *mailbox) findRole(role string) string {
	list, err := m.folders()
	if err != nil {
		return ""
	}
	found := rolesOf(list)
	for _, l := range list {
		if found[l.Mailbox] == role {
			return l.Mailbox
		}
	}
	return ""
}

// --- create_folder ---

type folderArgs struct {
	Name string `json:"name"`
}

func createFolder(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a folderArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return nil, errors.New("name required")
	}
	m, _, err := open(ctx, cfg, "", false)
	if err != nil {
		return nil, err
	}
	defer m.close()
	if err := m.Create(name, nil).Wait(); err != nil {
		// Not every server says ALREADYEXISTS, and each words it its own way.
		if m.has(name) {
			return nil, fmt.Errorf("folder %q already exists", name)
		}
		return nil, fmt.Errorf("create folder %q: %w", name, m.wrap(err))
	}
	// Mail programs that show only subscribed folders would hide it.
	_ = m.Subscribe(name).Wait()
	return map[string]any{"created": name}, nil
}

// has says whether a folder of that name is there.
func (m *mailbox) has(name string) bool {
	list, err := m.folders()
	if err != nil {
		return false
	}
	for _, l := range list {
		if l.Mailbox == name || (strings.EqualFold(l.Mailbox, "INBOX") && strings.EqualFold(name, "INBOX")) {
			return !hasAttr(l.Attrs, imap.MailboxAttrNonExistent)
		}
	}
	return false
}

// --- search ---

type searchArgs struct {
	Folder  string `json:"folder"`
	Query   string `json:"query"`
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Since   string `json:"since"`
	Before  string `json:"before"`
	Unseen  bool   `json:"unseen"`
	Limit   int    `json:"limit"`
	// BeforeUID pages: only messages whose UID is below it. A cursor, not an
	// offset, so messages moved or deleted between pages shift nothing.
	BeforeUID uint32 `json:"before_uid"`
}

type summary struct {
	UID            uint32   `json:"uid"`
	Date           string   `json:"date"`
	From           string   `json:"from"`
	To             []string `json:"to"`
	Subject        string   `json:"subject"`
	Flags          []string `json:"flags"`
	Size           int64    `json:"size"`
	HasAttachments bool     `json:"has_attachments"`
}

func search(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a searchArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	crit := &imap.SearchCriteria{}
	if q := strings.TrimSpace(a.Query); q != "" {
		crit.Text = []string{q}
	}
	for k, v := range map[string]string{"From": a.From, "To": a.To, "Subject": a.Subject} {
		if v = strings.TrimSpace(v); v != "" {
			crit.Header = append(crit.Header, imap.SearchCriteriaHeaderField{Key: k, Value: v})
		}
	}
	var err error
	if crit.Since, err = day(a.Since); err != nil {
		return nil, err
	}
	if crit.Before, err = day(a.Before); err != nil {
		return nil, err
	}
	if a.Unseen {
		crit.NotFlag = []imap.Flag{imap.FlagSeen}
	}
	folder := folderOf(a.Folder)
	if a.BeforeUID == 1 {
		return map[string]any{"folder": folder, "total": 0, "messages": []summary{}, "more": 0}, nil
	}
	if a.BeforeUID > 1 {
		crit.UID = []imap.UIDSet{{imap.UIDRange{Start: 1, Stop: imap.UID(a.BeforeUID - 1)}}}
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	m, _, err := open(ctx, cfg, folder, true)
	if err != nil {
		return nil, err
	}
	defer m.close()
	// Search and fetch by sequence number, asking for the UID as a fetch item.
	// A UID FETCH is matched to its response by the UID inside it, and
	// go-imap silently drops any response that lacks one, so a server that
	// omits or reorders it (total: 3, messages: []) loses every message.
	data, err := m.Search(crit, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %w", m.wrap(err))
	}
	all := data.AllSeqNums()
	sort.Slice(all, func(i, j int) bool { return all[i] > all[j] })
	total := len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	out := []summary{}
	if len(all) > 0 {
		msgs, err := m.Fetch(imap.SeqSetNum(all...), &imap.FetchOptions{
			UID: true, Envelope: true, Flags: true, RFC822Size: true,
		}).Collect()
		if err != nil {
			return nil, fmt.Errorf("fetch: %w", m.wrap(err))
		}
		attach := m.attachments(all)
		for _, msg := range msgs {
			s := summarize(msg)
			s.HasAttachments = attach[msg.SeqNum]
			out = append(out, s)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].UID > out[j].UID })
		if len(out) < len(all) {
			return nil, fmt.Errorf("fetch: server returned %d of %d matching messages", len(out), len(all))
		}
	}
	res := map[string]any{"folder": folder, "total": total, "messages": out, "more": total - len(out)}
	if total > len(out) && len(out) > 0 {
		res["next_before_uid"] = out[len(out)-1].UID
	}
	return res, nil
}

func day(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q must be YYYY-MM-DD", s)
	}
	return t, nil
}

func summarize(msg *imapclient.FetchMessageBuffer) summary {
	s := summary{UID: uint32(msg.UID), Size: msg.RFC822Size, Flags: flagNames(msg.Flags)}
	if e := msg.Envelope; e != nil {
		s.Subject = clean(e.Subject)
		s.From = firstAddr(e.From)
		s.To = addrs(e.To)
		if !e.Date.IsZero() {
			s.Date = e.Date.Format(time.RFC3339)
		}
	}
	if s.Date == "" && !msg.InternalDate.IsZero() {
		s.Date = msg.InternalDate.Format(time.RFC3339)
	}
	return s
}

// structureWait caps the optional attachment lookup.
const structureWait = 4 * time.Second

// attachments reports, by sequence number, which messages carry an
// attachment. It is best effort and a separate fetch: some servers (smtp4dev
// on a malformed part) answer BODYSTRUCTURE with an untagged BAD and never
// finish the command, which would otherwise take the whole search with it.
// On a stall the connection is dropped and has_attachments stays false.
func (m *mailbox) attachments(seqs []uint32) map[uint32]bool {
	res := make(chan map[uint32]bool, 1)
	go func() {
		msgs, err := m.Fetch(imap.SeqSetNum(seqs...), &imap.FetchOptions{
			BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
		}).Collect()
		out := map[uint32]bool{}
		if err == nil {
			for _, msg := range msgs {
				out[msg.SeqNum] = hasAttachment(msg.BodyStructure)
			}
		}
		res <- out
	}()
	select {
	case out := <-res:
		return out
	case <-time.After(structureWait):
		_ = m.Close()
		return nil
	}
}

func hasAttachment(bs imap.BodyStructure) bool {
	found := false
	if bs == nil {
		return false
	}
	bs.Walk(func(_ []int, part imap.BodyStructure) bool {
		if d := part.Disposition(); d != nil && strings.EqualFold(d.Value, "attachment") {
			found = true
		}
		if sp, ok := part.(*imap.BodyStructureSinglePart); ok && sp.Filename() != "" {
			found = true
		}
		return !found
	})
	return found
}

func flagNames(fs []imap.Flag) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, strings.ToLower(strings.TrimPrefix(string(f), "\\")))
	}
	return out
}

func addrText(a imap.Address) string {
	addr := a.Addr()
	if a.Name != "" {
		return clean(a.Name) + " <" + addr + ">"
	}
	return addr
}

func firstAddr(xs []imap.Address) string {
	if len(xs) == 0 {
		return ""
	}
	return addrText(xs[0])
}

func addrs(xs []imap.Address) []string {
	out := []string{}
	for _, a := range xs {
		out = append(out, addrText(a))
	}
	return out
}

// --- read ---

type readArgs struct {
	Folder   string `json:"folder"`
	UID      uint32 `json:"uid"`
	MaxChars int    `json:"max_chars"`
	MarkRead bool   `json:"mark_read"`
}

// seqOfUID maps a UID to its sequence number (see search: a UID FETCH would
// lose the reply on a server that leaves the UID out of it).
func (m *mailbox) seqOfUID(uid uint32) (imap.SeqSet, error) {
	data, err := m.Search(&imap.SearchCriteria{UID: []imap.UIDSet{imap.UIDSetNum(imap.UID(uid))}}, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	seqs := data.AllSeqNums()
	if len(seqs) == 0 {
		return nil, fmt.Errorf("no message with uid %d", uid)
	}
	return imap.SeqSetNum(seqs[0]), nil
}

// fetchRaw fetches one message's full source. peek leaves \Seen alone.
func (m *mailbox) fetchRaw(uid uint32, peek bool) (*imapclient.FetchMessageBuffer, []byte, error) {
	set, err := m.seqOfUID(uid)
	if err != nil {
		return nil, nil, err
	}
	head, err := m.Fetch(set, &imap.FetchOptions{UID: true, RFC822Size: true}).Collect()
	if err != nil {
		return nil, nil, err
	}
	if len(head) == 0 {
		return nil, nil, fmt.Errorf("no message with uid %d", uid)
	}
	if head[0].RFC822Size > maxMessage {
		return nil, nil, fmt.Errorf("message is %d MB; over the %d MB limit", head[0].RFC822Size>>20, maxMessage>>20)
	}
	section := &imap.FetchItemBodySection{Peek: peek}
	msgs, err := m.Fetch(set, &imap.FetchOptions{
		UID: true, Envelope: true, Flags: true, RFC822Size: true, BodySection: []*imap.FetchItemBodySection{section},
	}).Collect()
	if err != nil {
		return nil, nil, err
	}
	if len(msgs) == 0 {
		return nil, nil, fmt.Errorf("no message with uid %d", uid)
	}
	return msgs[0], msgs[0].FindBodySection(section), nil
}

func read(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a readArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.UID == 0 {
		return nil, errors.New("uid required")
	}
	folder := folderOf(a.Folder)
	m, _, err := open(ctx, cfg, folder, !a.MarkRead)
	if err != nil {
		return nil, err
	}
	defer m.close()
	msg, body, err := m.fetchRaw(a.UID, !a.MarkRead)
	if err != nil {
		return nil, err
	}
	p, err := parse(body, -1)
	if err != nil {
		return nil, err
	}
	max := a.MaxChars
	if max <= 0 {
		max = 20000
	}
	text, cut := truncate(p.text(), max)
	out := map[string]any{
		"folder": folder, "uid": a.UID, "message_id": p.messageID, "date": p.date,
		"from": p.from, "to": p.to, "cc": p.cc, "reply_to": p.replyTo, "subject": p.subject,
		"flags": flagNames(msg.Flags), "text": text, "truncated": cut, "attachments": p.attachments,
	}
	return out, nil
}

// --- move / set_flags / delete ---

type uidsArgs struct {
	Folder   string   `json:"folder"`
	UIDs     []uint32 `json:"uids"`
	ToFolder string   `json:"to_folder"`
	Seen     *bool    `json:"seen"`
	Flagged  *bool    `json:"flagged"`
}

func (a uidsArgs) set() (imap.UIDSet, error) {
	if len(a.UIDs) == 0 {
		return nil, errors.New("uids required")
	}
	var set imap.UIDSet
	for _, u := range a.UIDs {
		set.AddNum(imap.UID(u))
	}
	return set, nil
}

func move(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a uidsArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	set, err := a.set()
	if err != nil {
		return nil, err
	}
	to := strings.TrimSpace(a.ToFolder)
	if to == "" {
		return nil, errors.New("to_folder required")
	}
	folder := folderOf(a.Folder)
	m, _, err := open(ctx, cfg, folder, false)
	if err != nil {
		return nil, err
	}
	defer m.close()
	if _, err := m.Move(set, to).Wait(); err != nil {
		return nil, fmt.Errorf("move: %w", err)
	}
	return map[string]any{"moved": len(a.UIDs), "from": folder, "to": to}, nil
}

func setFlags(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a uidsArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	set, err := a.set()
	if err != nil {
		return nil, err
	}
	if a.Seen == nil && a.Flagged == nil {
		return nil, errors.New("set seen or flagged")
	}
	var add, del []imap.Flag
	for flag, v := range map[imap.Flag]*bool{imap.FlagSeen: a.Seen, imap.FlagFlagged: a.Flagged} {
		switch {
		case v == nil:
		case *v:
			add = append(add, flag)
		default:
			del = append(del, flag)
		}
	}
	folder := folderOf(a.Folder)
	m, _, err := open(ctx, cfg, folder, false)
	if err != nil {
		return nil, err
	}
	defer m.close()
	for op, flags := range map[imap.StoreFlagsOp][]imap.Flag{imap.StoreFlagsAdd: add, imap.StoreFlagsDel: del} {
		if len(flags) == 0 {
			continue
		}
		if err := m.Store(set, &imap.StoreFlags{Op: op, Silent: true, Flags: flags}, nil).Close(); err != nil {
			return nil, fmt.Errorf("store flags: %w", err)
		}
	}
	return map[string]any{"updated": len(a.UIDs)}, nil
}

func remove(ctx context.Context, _ builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a uidsArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	set, err := a.set()
	if err != nil {
		return nil, err
	}
	folder := folderOf(a.Folder)
	m, _, err := open(ctx, cfg, folder, false)
	if err != nil {
		return nil, err
	}
	defer m.close()
	trash := m.findRole(roleTrash)
	if trash != "" && !strings.EqualFold(trash, folder) {
		if _, err := m.Move(set, trash).Wait(); err != nil {
			return nil, fmt.Errorf("move to %s: %w", trash, err)
		}
		return map[string]any{"deleted": len(a.UIDs), "moved_to": trash}, nil
	}
	if err := m.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
		return nil, fmt.Errorf("delete: %w", err)
	}
	var exp *imapclient.ExpungeCommand
	if m.Caps().Has(imap.CapUIDPlus) {
		exp = m.UIDExpunge(set)
	} else {
		exp = m.Expunge()
	}
	if err := exp.Close(); err != nil {
		return nil, fmt.Errorf("expunge: %w", err)
	}
	return map[string]any{"deleted": len(a.UIDs), "permanent": true}, nil
}

// --- save_attachment ---

type saveArgs struct {
	Folder string `json:"folder"`
	UID    uint32 `json:"uid"`
	Index  *int   `json:"index"`
	Path   string `json:"path"`
}

func saveAttachment(ctx context.Context, env builtin.Env, cfg builtin.Config, raw json.RawMessage) (any, error) {
	var a saveArgs
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.UID == 0 || a.Index == nil {
		return nil, errors.New("uid and index required")
	}
	folder := folderOf(a.Folder)
	m, _, err := open(ctx, cfg, folder, true)
	if err != nil {
		return nil, err
	}
	defer m.close()
	_, body, err := m.fetchRaw(a.UID, true)
	if err != nil {
		return nil, err
	}
	p, err := parse(body, *a.Index)
	if err != nil {
		return nil, err
	}
	if p.picked == nil {
		return nil, fmt.Errorf("message %d has no attachment %d (it has %d)", a.UID, *a.Index, len(p.attachments))
	}
	name := safeName(p.picked.meta.Filename, *a.Index)
	dst := strings.TrimSpace(a.Path)
	if dst == "" {
		dst = path.Join("mail", name)
	} else if strings.HasSuffix(dst, "/") {
		dst = path.Join(dst, name)
	}
	if err := env.WriteFile(ctx, dst, p.picked.data); err != nil {
		return nil, err
	}
	return map[string]any{"path": dst, "filename": p.picked.meta.Filename, "size": len(p.picked.data)}, nil
}

func safeName(name string, index int) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if name == "" || name == "." || name == "/" || name == ".." {
		return fmt.Sprintf("attachment-%d", index)
	}
	return name
}
