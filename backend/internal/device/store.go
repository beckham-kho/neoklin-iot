package device

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("mesin tidak ditemukan")

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

const applyStatusSQL = `
WITH prev AS (
    SELECT state FROM machines WHERE outlet_code = $1 AND machine_code = $2
)
INSERT INTO machines (outlet_code, machine_code, online, state, course, remain, error, code, speed, reservable, payable, last_seen)
VALUES ($1, $2, true, $3, $4, $5, $6, $7, $8, $9, $10, now())
ON CONFLICT (outlet_code, machine_code) DO UPDATE SET
    online     = true,
    state      = EXCLUDED.state,
    course     = EXCLUDED.course,
    remain     = EXCLUDED.remain,
    error      = EXCLUDED.error,
    code       = EXCLUDED.code,
    speed      = EXCLUDED.speed,
    reservable = EXCLUDED.reservable,
    payable    = EXCLUDED.payable,
    last_seen  = now(),
    updated_at = now()
RETURNING id, (SELECT state FROM prev)`

func (s *Store) ApplyStatus(ctx context.Context, outlet, machine string, st Status) (int64, string, error) {
	var id int64
	var prev *string
	err := s.pool.QueryRow(ctx, applyStatusSQL,
		outlet, machine, st.State, st.Course, st.Remain, st.Error, st.Code, st.Speed, st.Reservable, st.Payable,
	).Scan(&id, &prev)
	if err != nil {
		return 0, "", err
	}
	if prev == nil {
		return id, "", nil
	}
	return id, *prev, nil
}

func (s *Store) SetOffline(ctx context.Context, outlet, machine string) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE machines SET online = false, updated_at = now() WHERE outlet_code = $1 AND machine_code = $2 AND online`,
		outlet, machine)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *Store) MarkStaleOffline(ctx context.Context, after time.Duration) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
UPDATE machines SET online = false, updated_at = now()
WHERE online AND last_seen < now() - make_interval(secs => $1::float8)
RETURNING outlet_code || '/' || machine_code`, after.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

const ensureMachineSQL = `
INSERT INTO machines (outlet_code, machine_code) VALUES ($1, $2)
ON CONFLICT (outlet_code, machine_code) DO UPDATE SET outlet_code = EXCLUDED.outlet_code
RETURNING id`

func (s *Store) InsertEvent(ctx context.Context, outlet, machine string, ev Event) (int64, bool, error) {
	var machineID int64
	if err := s.pool.QueryRow(ctx, ensureMachineSQL, outlet, machine).Scan(&machineID); err != nil {
		return 0, false, err
	}
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO machine_events (machine_id, event, type, detail, device_ts)
		 VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
		machineID, ev.Event, ev.Type, ev.Detail, ev.TS)
	if err != nil {
		return 0, false, err
	}
	return machineID, tag.RowsAffected() == 1, nil
}

const machineColumns = `id, outlet_code, machine_code, name, online, state, course, remain, error, code, speed, reservable, payable, last_seen, updated_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanMachine(row scanner) (Machine, error) {
	var m Machine
	err := row.Scan(&m.ID, &m.Outlet, &m.Machine, &m.Name, &m.Online, &m.State, &m.Course, &m.Remain,
		&m.Error, &m.Code, &m.Speed, &m.Reservable, &m.Payable, &m.LastSeen, &m.UpdatedAt)
	if err != nil {
		return m, err
	}
	m.DeviceID = m.Outlet + "/" + m.Machine
	m.Reservable = m.Reservable && m.Online
	return m, nil
}

func (s *Store) List(ctx context.Context) ([]Machine, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+machineColumns+` FROM machines ORDER BY outlet_code, machine_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	machines := []Machine{}
	for rows.Next() {
		m, err := scanMachine(rows)
		if err != nil {
			return nil, err
		}
		machines = append(machines, m)
	}
	return machines, rows.Err()
}

func (s *Store) Get(ctx context.Context, outlet, machine string) (Machine, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT `+machineColumns+` FROM machines WHERE outlet_code = $1 AND machine_code = $2`, outlet, machine)
	m, err := scanMachine(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) Events(ctx context.Context, outlet, machine string, limit int) ([]EventRecord, error) {
	rows, err := s.pool.Query(ctx, `
SELECT e.id, e.event, e.type, e.detail, e.device_ts, e.received_at
FROM machine_events e
JOIN machines m ON m.id = e.machine_id
WHERE m.outlet_code = $1 AND m.machine_code = $2
ORDER BY e.id DESC
LIMIT $3`, outlet, machine, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := []EventRecord{}
	for rows.Next() {
		var e EventRecord
		if err := rows.Scan(&e.ID, &e.Event, &e.Type, &e.Detail, &e.DeviceTS, &e.ReceivedAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}
