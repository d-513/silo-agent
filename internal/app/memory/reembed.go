package memory

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"silo.agent/internal/db"
)

// ReembedTick is how often Reembed looks for memories of another model.
const ReembedTick = 30 * time.Second

const (
	// reembedBatch memories go to the model in one request, and at most
	// reembedBatches requests a tick: a store catches up in minutes without
	// taking a small machine's embedder from the conversations.
	reembedBatch   = 32
	reembedBatches = 4
	// reembedRest is how long a failure rests the sweep.
	reembedRest = 15 * time.Minute
)

// reembedPause (unix nanos) holds Reembed back after a failure.
var reembedPause atomic.Int64

// Reembed embeds again, with the embedding model now set, the memories an
// earlier one embedded: vectors of two models share no space, so until then
// a search by meaning cannot find them (their words still can). It is what
// lets an operator change embedding_model, or move off the machine's
// default, and keep what the Bots remember. It returns how many it moved.
// Retired memories are moved too: they can be put back.
func (s *Service) Reembed(ctx context.Context, now time.Time) int {
	model := s.models.EmbedModelID()
	if s.db == nil || model == "" || now.UnixNano() < reembedPause.Load() {
		return 0
	}
	moved := 0
	for range reembedBatches {
		var rows []db.Memory
		// One Bot at a time: an embedding is recorded as that Bot's call.
		var botID string
		s.db.Model(&db.Memory{}).Where("embed_model <> ?", model).Order("bot_id").Limit(1).Pluck("bot_id", &botID)
		if botID == "" {
			return moved
		}
		if err := s.db.Select("id, content, embed_model").Where("bot_id = ? AND embed_model <> ?", botID, model).
			Order("id").Limit(reembedBatch).Find(&rows).Error; err != nil || len(rows) == 0 {
			return moved
		}
		texts := make([]string, len(rows))
		for i, r := range rows {
			texts[i] = r.Content
		}
		vecs, used, err := s.models.Embed(ctx, botID, texts)
		if err != nil || len(vecs) != len(rows) {
			log.Printf("memory: embedding bot %s's memories again with %s: %v", botID, model, err)
			reembedPause.Store(now.Add(reembedRest).UnixNano())
			return moved
		}
		for i, r := range rows {
			// Only the row as it was read: one rewritten meanwhile has the
			// new model's vector of its new words already.
			res := s.db.Model(&db.Memory{}).Where("id = ? AND embed_model = ? AND content = ?", r.ID, r.EmbedModel, r.Content).
				Updates(map[string]any{"embedding": vecs[i], "embed_model": used})
			if res.Error != nil {
				log.Printf("memory: keeping memory %s's new embedding: %v", r.ID, res.Error)
				reembedPause.Store(now.Add(reembedRest).UnixNano())
				return moved
			}
			moved += int(res.RowsAffected)
		}
	}
	return moved
}
