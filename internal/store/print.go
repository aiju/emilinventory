package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// PrintLabel is one label in a print job.
type PrintLabel struct {
	ItemID   int64 `json:"item_id"`
	WithName bool  `json:"with_name"`
	Half     bool  `json:"half,omitempty"` // on one half of the label (if the roll allows)
}

type PrintJob struct {
	ID        int64        `json:"id"`
	Labels    []PrintLabel `json:"labels"`
	Status    string       `json:"status"` // queued, printing, done, failed
	Error     string       `json:"error,omitempty"`
	CreatedAt int64        `json:"created_at"`
	UpdatedAt int64        `json:"updated_at"`
}

func (s *Store) EnqueuePrint(ctx context.Context, labels []PrintLabel) (*PrintJob, error) {
	if len(labels) == 0 || len(labels) > 100 {
		return nil, invalidf("a print job needs 1-100 labels")
	}
	b, _ := json.Marshal(labels)
	now := s.nowMs()
	res, err := s.db.ExecContext(ctx, "INSERT INTO print_jobs (labels, created_at, updated_at) VALUES (?, ?, ?)", string(b), now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.PrintJob(ctx, id)
}

func scanPrintJob(r scanner) (*PrintJob, error) {
	var j PrintJob
	var labels string
	if err := r.Scan(&j.ID, &labels, &j.Status, &j.Error, &j.CreatedAt, &j.UpdatedAt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(labels), &j.Labels)
	return &j, nil
}

const printJobCols = "id, labels, status, error, created_at, updated_at"

func (s *Store) PrintJob(ctx context.Context, id int64) (*PrintJob, error) {
	j, err := scanPrintJob(s.db.QueryRowContext(ctx, "SELECT "+printJobCols+" FROM print_jobs WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ClaimPrintJob marks the oldest queued job as printing and returns it (nil if none).
func (s *Store) ClaimPrintJob(ctx context.Context) (*PrintJob, error) {
	var job *PrintJob
	err := s.tx(ctx, func(tx *sql.Tx) error {
		j, err := scanPrintJob(tx.QueryRowContext(ctx, "SELECT "+printJobCols+" FROM print_jobs WHERE status = 'queued' ORDER BY id LIMIT 1"))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		j.Status = "printing"
		j.UpdatedAt = s.nowMs()
		if _, err := tx.ExecContext(ctx, "UPDATE print_jobs SET status = 'printing', updated_at = ? WHERE id = ?", j.UpdatedAt, j.ID); err != nil {
			return err
		}
		job = j
		return nil
	})
	return job, err
}

func (s *Store) FinishPrintJob(ctx context.Context, id int64, errMsg string) error {
	status := "done"
	if errMsg != "" {
		status = "failed"
	}
	res, err := s.db.ExecContext(ctx, "UPDATE print_jobs SET status = ?, error = ?, updated_at = ? WHERE id = ? AND status = 'printing'",
		status, errMsg, s.nowMs(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ExpirePrintJobs fails jobs nobody picked up or reported back on in time,
// so they don't print hours later by surprise.
func (s *Store) ExpirePrintJobs(ctx context.Context, queued, printing time.Duration) error {
	now := s.nowMs()
	if _, err := s.db.ExecContext(ctx, "UPDATE print_jobs SET status = 'failed', error = 'the printer helper didn''t pick it up', updated_at = ? WHERE status = 'queued' AND created_at < ?",
		now, now-queued.Milliseconds()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE print_jobs SET status = 'failed', error = 'the printer helper didn''t report back', updated_at = ? WHERE status = 'printing' AND updated_at < ?",
		now, now-printing.Milliseconds())
	return err
}
