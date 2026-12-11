package db

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type Session struct {
	ID               int64
	SessionID        string
	Username         string
	NasIP            string
	CallingStationID string
	StartedAt        time.Time
	UpdatedAt        time.Time
	StoppedAt        *time.Time
	BytesIn          int64
	BytesOut         int64
	SessionTime      int64
	TerminateCause   string
	Status           string
}

func (d *DB) UpsertSessionStart(sessionID, username, nasIP, callingStationID string, startedAt time.Time) error {
	_, err := d.sql.Exec(`
		INSERT INTO sessions (session_id, username, nas_ip, calling_station_id, started_at, updated_at, status)
		VALUES (?, ?, ?, ?, ?, ?, 'active')
		ON CONFLICT(session_id) DO UPDATE SET
			updated_at         = excluded.updated_at,
			calling_station_id = excluded.calling_station_id,
			status             = 'active'`,
		sessionID, username, nasIP, callingStationID,
		startedAt.UTC().Format("2006-01-02 15:04:05"),
		startedAt.UTC().Format("2006-01-02 15:04:05"),
	)
	return err
}

func (d *DB) OnlineUsernames() (map[string]bool, error) {
	rows, err := d.sql.Query(`SELECT DISTINCT username FROM sessions WHERE status = 'active'`)
	if err != nil {
		return nil, fmt.Errorf("online usernames: %w", err)
	}
	defer func() { _ = rows.Close() }()
	online := make(map[string]bool)
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		online[u] = true
	}
	return online, rows.Err()
}

func (d *DB) UpdateSessionInterim(sessionID string, bytesIn, bytesOut, sessionTime int64) error {
	_, err := d.sql.Exec(`
		UPDATE sessions
		SET bytes_in = ?, bytes_out = ?, session_time = ?, updated_at = ?
		WHERE session_id = ?`,
		bytesIn, bytesOut, sessionTime,
		time.Now().UTC().Format("2006-01-02 15:04:05"),
		sessionID,
	)
	return err
}

func (d *DB) StopSession(sessionID string, bytesIn, bytesOut, sessionTime int64, terminateCause string, stoppedAt time.Time) error {
	_, err := d.sql.Exec(`
		UPDATE sessions
		SET bytes_in = ?, bytes_out = ?, session_time = ?,
		    terminate_cause = ?, stopped_at = ?, updated_at = ?, status = 'stopped'
		WHERE session_id = ?`,
		bytesIn, bytesOut, sessionTime,
		terminateCause,
		stoppedAt.UTC().Format("2006-01-02 15:04:05"),
		stoppedAt.UTC().Format("2006-01-02 15:04:05"),
		sessionID,
	)
	return err
}

func (d *DB) GetActiveSessionByID(id int64) (*Session, error) {
	rows, err := d.sql.Query(`
		SELECT id, session_id, username, nas_ip, calling_station_id, started_at, updated_at,
		       stopped_at, bytes_in, bytes_out, session_time, terminate_cause, status
		FROM sessions WHERE id = ? AND status = 'active'`, id)
	if err != nil {
		return nil, fmt.Errorf("get active session: %w", err)
	}
	defer func() { _ = rows.Close() }()
	sessions, err := scanSessions(rows)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, ErrSessionNotFound
	}
	return &sessions[0], nil
}

func (d *DB) GetActiveSessionsByUser(username string) ([]Session, error) {
	rows, err := d.sql.Query(`
		SELECT id, session_id, username, nas_ip, calling_station_id, started_at, updated_at,
		       stopped_at, bytes_in, bytes_out, session_time, terminate_cause, status
		FROM sessions WHERE username = ? AND status = 'active'`, username)
	if err != nil {
		return nil, fmt.Errorf("get active sessions by user: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanSessions(rows)
}

func (d *DB) ListActiveSessions() ([]Session, error) {
	rows, err := d.sql.Query(`
		SELECT id, session_id, username, nas_ip, calling_station_id, started_at, updated_at,
		       stopped_at, bytes_in, bytes_out, session_time, terminate_cause, status
		FROM sessions WHERE status = 'active' ORDER BY started_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list active sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanSessions(rows)
}

// ListSessions returns active sessions plus those started or stopped at or after since.
// An empty username matches all users.
func (d *DB) ListSessions(username string, since time.Time) ([]Session, error) {
	from := since.UTC().Format("2006-01-02 15:04:05")
	rows, err := d.sql.Query(`
		SELECT id, session_id, username, nas_ip, calling_station_id, started_at, updated_at,
		       stopped_at, bytes_in, bytes_out, session_time, terminate_cause, status
		FROM sessions
		WHERE (? = '' OR username = ?)
		  AND (status = 'active' OR started_at >= ? OR stopped_at >= ?)
		ORDER BY started_at DESC`, username, username, from, from)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanSessions(rows)
}

type ConnectionTimes struct {
	LastConnected    time.Time
	LastDisconnected time.Time
}

func (d *DB) ConnectionTimes() (map[string]ConnectionTimes, error) {
	rows, err := d.sql.Query(`
		SELECT username,
		       MAX(started_at),
		       MAX(CASE WHEN status = 'stopped' THEN stopped_at END)
		FROM sessions GROUP BY username`)
	if err != nil {
		return nil, fmt.Errorf("connection times: %w", err)
	}
	defer func() { _ = rows.Close() }()
	times := make(map[string]ConnectionTimes)
	for rows.Next() {
		var username string
		var connected, disconnected interface{}
		if err := rows.Scan(&username, &connected, &disconnected); err != nil {
			return nil, fmt.Errorf("scan connection times: %w", err)
		}
		times[username] = ConnectionTimes{
			LastConnected:    parseTime(connected),
			LastDisconnected: parseTime(disconnected),
		}
	}
	return times, rows.Err()
}

func scanSessions(rows *sql.Rows) ([]Session, error) {
	var sessions []Session
	for rows.Next() {
		var s Session
		var startedAt, updatedAt, stoppedAtRaw interface{}
		err := rows.Scan(&s.ID, &s.SessionID, &s.Username, &s.NasIP, &s.CallingStationID,
			&startedAt, &updatedAt, &stoppedAtRaw,
			&s.BytesIn, &s.BytesOut, &s.SessionTime,
			&s.TerminateCause, &s.Status)
		if err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		s.StartedAt = parseTime(startedAt)
		s.UpdatedAt = parseTime(updatedAt)
		if stoppedAtRaw != nil {
			t := parseTime(stoppedAtRaw)
			if !t.IsZero() {
				s.StoppedAt = &t
			}
		}
		sessions = append(sessions, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if sessions == nil {
		sessions = []Session{}
	}
	return sessions, nil
}

var ErrSessionNotFound = errors.New("session not found")

var timeFormats = []string{
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05Z",
	"2006-01-02T15:04:05",
	time.RFC3339,
	time.RFC3339Nano,
}

func parseTime(v interface{}) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case string:
		return parseTimeString(t)
	case []byte:
		return parseTimeString(string(t))
	}
	return time.Time{}
}

func parseTimeString(s string) time.Time {
	for _, f := range timeFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
