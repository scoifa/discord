package events

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

var (
	ErrEvent        = errors.New("event not found")
	ErrClosed       = errors.New("event registrations are closed")
	ErrUnregistered = errors.New("you are not registered for this event")
	ErrFeedback     = errors.New("feedback is available to confirmed attendees after the event starts")
	ErrReminder     = errors.New("reminder unavailable for this registration")
)

//go:embed migrations/001.sql
var schema string

//go:embed migrations/002.sql
var teamSchema string

type Store struct{ db *sql.DB }

type Kind string

const (
	Meetup      Kind = "event"
	Competition Kind = "competition"
)

type Event struct {
	ID          int64
	Title       string
	Kind        Kind
	Description string
	Starts      time.Time
	Capacity    int
	Registered  int
	Waiting     int
}

func Open(ctx context.Context, path, guild string) (*Store, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	err = s.transact(ctx, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		migrations := []struct {
			version int
			script  string
		}{{1, schema}, {2, teamSchema}}
		if version > migrations[len(migrations)-1].version {
			return fmt.Errorf("database schema version %d is newer than this bot", version)
		}
		for _, migration := range migrations {
			if version >= migration.version {
				continue
			}
			if _, err := tx.ExecContext(ctx, migration.script); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", migration.version)); err != nil {
				return err
			}
		}
		var saved string
		err := tx.QueryRowContext(ctx, "SELECT id FROM guild").Scan(&saved)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, "INSERT INTO guild (id) VALUES (?)", guild)
			return err
		}
		if err != nil {
			return err
		}
		if saved != guild {
			return fmt.Errorf("database belongs to another guild")
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize event database: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) transact(ctx context.Context, run func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Create(ctx context.Context, e Event, now time.Time) (int64, error) {
	if strings.TrimSpace(e.Title) == "" || utf8.RuneCountInString(e.Title) > 100 ||
		utf8.RuneCountInString(e.Description) > 250 || !e.Starts.After(now) || e.Capacity < 1 || e.Capacity > 5000 {
		return 0, fmt.Errorf("event needs a title, a future start and capacity from 1 to 5000")
	}
	if e.Kind == "" {
		e.Kind = Meetup
	}
	if e.Kind != Meetup && e.Kind != Competition {
		return 0, fmt.Errorf("unknown event kind")
	}
	r, err := s.db.ExecContext(ctx, "INSERT INTO events (title, description, starts_at, capacity, kind) VALUES (?, ?, ?, ?, ?)",
		strings.TrimSpace(e.Title), strings.TrimSpace(e.Description), e.Starts.Unix(), e.Capacity, e.Kind)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *Store) Upcoming(ctx context.Context, now time.Time, kind Kind) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.title, e.description, e.starts_at, e.capacity,
			CASE e.kind
				WHEN 'competition' THEN (SELECT count(*) FROM teams WHERE event_id=e.id)
				ELSE (SELECT count(*) FROM registrations WHERE event_id=e.id AND confirmed=1)
			END,
			(SELECT count(*) FROM registrations WHERE event_id=e.id AND confirmed=0)
		FROM events e WHERE cancelled=0 AND starts_at>? AND e.kind=? ORDER BY starts_at, id LIMIT 5`, now.Unix(), kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var starts int64
		if err := rows.Scan(&e.ID, &e.Title, &e.Description, &starts, &e.Capacity, &e.Registered, &e.Waiting); err != nil {
			return nil, err
		}
		e.Starts, e.Kind = time.Unix(starts, 0), kind
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) Register(ctx context.Context, event int64, user string, now time.Time) (bool, error) {
	var confirmed bool
	err := s.transact(ctx, func(tx *sql.Tx) error {
		var starts int64
		var capacity, filled int
		var cancelled bool
		err := tx.QueryRowContext(ctx, `SELECT starts_at, cancelled, capacity,
			(SELECT count(*) FROM registrations WHERE event_id=events.id AND confirmed=1)
			FROM events WHERE id=? AND kind='event'`, event).Scan(&starts, &cancelled, &capacity, &filled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrEvent
		}
		if err != nil {
			return err
		}
		if cancelled || starts <= now.Unix() {
			return ErrClosed
		}
		confirmed = filled < capacity
		if _, err := tx.ExecContext(ctx, `INSERT INTO registrations (event_id, user_id, confirmed)
			VALUES (?, ?, ?) ON CONFLICT(event_id,user_id) DO NOTHING`, event, user, confirmed); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT confirmed FROM registrations WHERE event_id=? AND user_id=?", event, user).Scan(&confirmed)
	})
	return confirmed, err
}

func (s *Store) Withdraw(ctx context.Context, event int64, user string, now time.Time) error {
	return s.transact(ctx, func(tx *sql.Tx) error {
		var confirmed bool
		err := tx.QueryRowContext(ctx, "DELETE FROM registrations WHERE event_id=? AND user_id=? RETURNING confirmed", event, user).Scan(&confirmed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnregistered
		}
		if err != nil {
			return err
		}
		if confirmed {
			return promote(ctx, tx, event, now)
		}
		return nil
	})
}

func promote(ctx context.Context, tx *sql.Tx, event int64, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE registrations SET confirmed=1
		WHERE id=(SELECT r.id FROM registrations r JOIN events e ON e.id=r.event_id
		WHERE r.event_id=? AND r.confirmed=0 AND e.cancelled=0 AND e.starts_at>?
		ORDER BY r.id LIMIT 1)`, event, now.Unix())
	return err
}

func (s *Store) Status(ctx context.Context, event int64, user string) (string, error) {
	var cancelled, confirmed bool
	var position int
	err := s.db.QueryRowContext(ctx, `SELECT e.cancelled, r.confirmed,
        (SELECT count(*) FROM registrations q
         WHERE q.event_id=r.event_id AND q.confirmed=0 AND q.id<=r.id)
        FROM registrations r
		JOIN events e ON e.id=r.event_id WHERE r.event_id=? AND r.user_id=?`, event, user).Scan(&cancelled, &confirmed, &position)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrUnregistered
	case err != nil:
		return "", err
	case cancelled:
		return "Event cancelled.", nil
	case confirmed:
		return "Your seat is confirmed.", nil
	default:
		return fmt.Sprintf("You are on the waitlist. Your current position is %d.", position), nil
	}
}

func (s *Store) Cancel(ctx context.Context, event int64, now time.Time) error {
	result, err := s.db.ExecContext(ctx, "UPDATE events SET cancelled=1 WHERE id=? AND starts_at>? AND cancelled=0", event, now.Unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrClosed
	}
	return err
}

func (s *Store) SetReminder(ctx context.Context, event int64, user string, enabled bool, now time.Time) error {
	result, err := s.db.ExecContext(ctx, `UPDATE registrations SET reminder=?
		WHERE event_id=? AND user_id=? AND reminder_attempted=0 AND EXISTS
		(SELECT 1 FROM events WHERE id=? AND cancelled=0 AND starts_at>?)`, enabled, event, user, event, now.Unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrReminder
	}
	return err
}

type Reminder struct {
	User  string
	Title string
	Start time.Time
}

// ClaimReminder records the attempt before sending. A crash or an ambiguous
// Discord response cannot cause the bot to send a second DM for the same seat.
func (s *Store) ClaimReminder(ctx context.Context, now time.Time) (Reminder, bool, error) {
	var r Reminder
	var id, starts int64
	err := s.transact(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT r.id, r.user_id, e.title, e.starts_at
			FROM registrations r JOIN events e ON e.id=r.event_id
			WHERE r.confirmed=1 AND r.reminder=1 AND r.reminder_attempted=0 AND e.cancelled=0
			AND e.starts_at>? AND e.starts_at<=? ORDER BY e.starts_at, r.id LIMIT 1`,
			now.Unix(), now.Add(30*time.Minute).Unix()).Scan(&id, &r.User, &r.Title, &starts)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE registrations SET reminder_attempted=1 WHERE id=?", id)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Reminder{}, false, nil
	}
	r.Start = time.Unix(starts, 0)
	return r, err == nil, err
}

func (s *Store) Feedback(ctx context.Context, event int64, user string, rating int, now time.Time) error {
	if rating < 1 || rating > 5 {
		return fmt.Errorf("rating must be 1 to 5")
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO feedback (event_id, user_id, rating)
		SELECT e.id, r.user_id, ? FROM registrations r JOIN events e ON e.id=r.event_id
		WHERE e.id=? AND r.user_id=? AND r.confirmed=1 AND e.cancelled=0 AND e.starts_at<=?
		ON CONFLICT(event_id,user_id) DO UPDATE SET rating=excluded.rating`, rating, event, user, now.Unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrFeedback
	}
	return err
}

func (s *Store) FeedbackSummary(ctx context.Context, event int64) (int, float64, error) {
	var count int
	var average float64
	err := s.db.QueryRowContext(ctx, "SELECT count(*), coalesce(avg(rating),0) FROM feedback WHERE event_id=?", event).Scan(&count, &average)
	return count, average, err
}

func (s *Store) DeleteUser(ctx context.Context, user string, now time.Time) error {
	return s.transact(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "DELETE FROM registrations WHERE user_id=? RETURNING event_id, confirmed", user)
		if err != nil {
			return err
		}
		var promoteEvents []int64
		for rows.Next() {
			var event int64
			var confirmed bool
			if err := rows.Scan(&event, &confirmed); err != nil {
				rows.Close()
				return err
			}
			if confirmed {
				promoteEvents = append(promoteEvents, event)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, event := range promoteEvents {
			if err := promote(ctx, tx, event, now); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM feedback WHERE user_id=?", user); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM teams WHERE captain_id=?", user)
		return err
	})
}
