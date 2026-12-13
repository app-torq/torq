package tools

import (
	"context"
	"database/sql"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// RepairRef is a repair project that needs a tool.
type RepairRef = store.ListToolRepairsRow

// ReplaceRepairTools sets the inventory tools a repair project needs, in the
// given order; duplicates are dropped. Unknown tool ids are a field error on
// tool_ids.
func (s *Service) ReplaceRepairTools(ctx context.Context, repairID int64, toolIDs []int64) ([]Tool, error) {
	var out []Tool
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetRepair(ctx, repairID); err != nil {
			return notFound(err)
		}
		ids := make([]int64, 0, len(toolIDs))
		seen := map[int64]bool{}
		for _, id := range toolIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			ok, err := q.ToolExists(ctx, id)
			if err != nil {
				return err
			}
			if !ok {
				var v apperr.Validation
				v.Add("tool_ids", "validation.invalid_choice")
				return v.Err()
			}
			ids = append(ids, id)
		}
		if err := q.DeleteRepairLogTools(ctx, repairID); err != nil {
			return err
		}
		for i, id := range ids {
			if err := q.InsertRepairLogTool(ctx, store.InsertRepairLogToolParams{RepairLogID: repairID, ToolID: id, Position: int64(i + 1)}); err != nil {
				return err
			}
		}
		var err error
		out, err = repairTools(ctx, q, repairID)
		return err
	})
	return out, err
}

// RepairTools returns the inventory tools a repair project needs, in its
// order, with their places.
func (s *Service) RepairTools(ctx context.Context, repairID int64) ([]Tool, error) {
	return repairTools(ctx, store.New(s.DB.Reader), repairID)
}

func repairTools(ctx context.Context, q *store.Queries, repairID int64) ([]Tool, error) {
	rows, err := q.ListRepairLogTools(ctx, repairID)
	if err != nil {
		return nil, err
	}
	out := make([]Tool, 0, len(rows))
	for _, r := range rows {
		out = append(out, withPlace(store.GetToolWithPlaceRow(r)))
	}
	return out, nil
}

// ToolRepairs returns the repair projects that need a tool, most recently
// updated first, limited to the vehicles in visible (nil: all).
func (s *Service) ToolRepairs(ctx context.Context, toolID int64, visible []int64) ([]RepairRef, error) {
	return store.New(s.DB.Reader).ListToolRepairs(ctx, store.ListToolRepairsParams{ToolID: toolID, Scope: db.Scope(visible)})
}
