package command

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("perintah tidak ditemukan")

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const commandSelect = `
SELECT c.id, m.outlet_code || '/' || m.machine_code, c.cmd, c.status, c.ref, c.attempts, c.last_error,
       c.payload, c.created_at, c.expires_at, c.sent_at, c.resolved_at
FROM commands c JOIN machines m ON m.id = c.machine_id`

type scanner interface {
	Scan(dest ...any) error
}

func scanCommand(row scanner) (Command, error) {
	var c Command
	var payload []byte
	err := row.Scan(&c.ID, &c.DeviceID, &c.Cmd, &c.Status, &c.Ref, &c.Attempts, &c.LastError,
		&payload, &c.CreatedAt, &c.ExpiresAt, &c.SentAt, &c.ResolvedAt)
	c.Payload = json.RawMessage(payload)
	return c, err
}

func (s *Store) Get(ctx context.Context, id int64) (Command, error) {
	c, err := scanCommand(s.pool.QueryRow(ctx, commandSelect+` WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) FindByRef(ctx context.Context, cmd, ref string) (Command, bool, error) {
	c, err := scanCommand(s.pool.QueryRow(ctx, commandSelect+` WHERE c.cmd = $1 AND c.ref = $2`, cmd, ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

func (s *Store) ListByMachine(ctx context.Context, outlet, machine string, limit int) ([]Command, error) {
	rows, err := s.pool.Query(ctx,
		commandSelect+` WHERE m.outlet_code = $1 AND m.machine_code = $2 ORDER BY c.id DESC LIMIT $3`,
		outlet, machine, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []Command{}
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Store) Insert(ctx context.Context, machineID int64, cmd string, payload []byte, ref string, expiresAt time.Time) (Command, bool, error) {
	var refArg *string
	if ref != "" {
		refArg = &ref
	}

	var id int64
	err := s.pool.QueryRow(ctx, `
INSERT INTO commands (machine_id, cmd, payload, ref, expires_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (cmd, ref) WHERE ref IS NOT NULL DO NOTHING
RETURNING id`, machineID, cmd, string(payload), refArg, expiresAt).Scan(&id)

	if errors.Is(err, pgx.ErrNoRows) {
		existing, found, ferr := s.FindByRef(ctx, cmd, ref)
		if ferr != nil {
			return Command{}, false, ferr
		}
		if !found {
			return Command{}, false, errors.New("konflik ref tetapi perintah tidak ditemukan")
		}
		return existing, false, nil
	}
	if err != nil {
		return Command{}, false, err
	}

	c, err := s.Get(ctx, id)
	return c, true, err
}

const claimSQL = `
WITH picked AS (
    SELECT id FROM commands
    WHERE status = 'pending' AND expires_at > now()
    ORDER BY id
    LIMIT $1
    FOR UPDATE SKIP LOCKED
), upd AS (
    UPDATE commands c
    SET status = 'sending', attempts = c.attempts + 1, updated_at = now()
    FROM picked
    WHERE c.id = picked.id
    RETURNING c.id, c.machine_id, c.payload, c.attempts
)
SELECT upd.id, m.outlet_code, m.machine_code, upd.payload, upd.attempts
FROM upd JOIN machines m ON m.id = upd.machine_id
ORDER BY upd.id`

func (s *Store) Claim(ctx context.Context, limit int) ([]Claimed, error) {
	rows, err := s.pool.Query(ctx, claimSQL, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []Claimed
	for rows.Next() {
		var c Claimed
		if err := rows.Scan(&c.ID, &c.Outlet, &c.Machine, &c.Payload, &c.Attempts); err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func (s *Store) MarkSent(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE commands SET status = 'sent', sent_at = now(), updated_at = now() WHERE id = $1 AND status = 'sending'`, id)
	return err
}

func (s *Store) Release(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE commands SET status = 'pending', attempts = GREATEST(attempts - 1, 0), updated_at = now() WHERE id = $1 AND status = 'sending'`, id)
	return err
}

func (s *Store) RecordFailure(ctx context.Context, id int64, message string, maxAttempts int) error {
	_, err := s.pool.Exec(ctx, `
UPDATE commands SET
    last_error  = $2,
    status      = CASE WHEN attempts >= $3 THEN 'failed' ELSE 'pending' END,
    resolved_at = CASE WHEN attempts >= $3 THEN now() ELSE NULL END,
    updated_at  = now()
WHERE id = $1 AND status = 'sending'`, id, message, maxAttempts)
	return err
}

func (s *Store) Sweep(ctx context.Context, confirmTimeout time.Duration) (expired, requeued, unconfirmed int64, err error) {
	tag, err := s.pool.Exec(ctx, `
UPDATE commands SET status = 'expired', last_error = 'kedaluwarsa sebelum terkirim', resolved_at = now(), updated_at = now()
WHERE status = 'pending' AND expires_at <= now()`)
	if err != nil {
		return
	}
	expired = tag.RowsAffected()

	tag, err = s.pool.Exec(ctx, `
UPDATE commands SET status = 'pending', updated_at = now()
WHERE status = 'sending' AND updated_at < now() - interval '30 seconds'`)
	if err != nil {
		return
	}
	requeued = tag.RowsAffected()

	tag, err = s.pool.Exec(ctx, `
UPDATE commands SET status = 'unconfirmed', last_error = 'terkirim tetapi mesin tidak mengonfirmasi', resolved_at = now(), updated_at = now()
WHERE status = 'sent' AND sent_at < now() - make_interval(secs => $1::float8)`, confirmTimeout.Seconds())
	if err != nil {
		return
	}
	unconfirmed = tag.RowsAffected()
	return
}

func (s *Store) resolve(ctx context.Context, id int64, status, note string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
UPDATE commands SET status = $2, last_error = $3, resolved_at = now(), updated_at = now()
WHERE id = $1 AND status IN ('sending', 'sent')`, id, status, note)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

type openCommand struct {
	id     int64
	cmd    string
	action string
}

func (s *Store) openCommands(ctx context.Context, machineID int64) ([]openCommand, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, cmd, COALESCE(payload ->> 'action', '')
FROM commands
WHERE machine_id = $1 AND status IN ('sending', 'sent')
ORDER BY id DESC
LIMIT 10`, machineID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []openCommand
	for rows.Next() {
		var c openCommand
		if err := rows.Scan(&c.id, &c.cmd, &c.action); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Store) ConfirmByEvent(ctx context.Context, machineID int64, event string) (int64, error) {
	open, err := s.openCommands(ctx, machineID)
	if err != nil {
		return 0, err
	}
	for _, c := range open {
		if !expects(c.cmd, c.action, event) {
			continue
		}
		ok, err := s.resolve(ctx, c.id, StatusConfirmed, "")
		if err != nil {
			return 0, err
		}
		if ok {
			return c.id, nil
		}
	}
	return 0, nil
}

func (s *Store) ResolveByCmd(ctx context.Context, machineID int64, cmd, status, note string) (int64, error) {
	open, err := s.openCommands(ctx, machineID)
	if err != nil {
		return 0, err
	}
	for _, c := range open {
		if c.cmd != cmd {
			continue
		}
		ok, err := s.resolve(ctx, c.id, status, note)
		if err != nil {
			return 0, err
		}
		if ok {
			return c.id, nil
		}
	}
	return 0, nil
}
