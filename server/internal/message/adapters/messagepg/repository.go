// Package messagepg is the Postgres adapter of message.Repository.
package messagepg

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores conversations in the message_streams, messages,
// message_mentions, message_files and message_reads tables.
type Repository struct{ pool *pgxpool.Pool }

var _ message.Repository = (*Repository)(nil)

// New returns a Repository over pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Mentions and files come in the same query as their message, so all are from
// the same moment.
const tenantMessages = `SELECT m.id, m.tenant_id, m.room_id, m.seq, m.rev, m.thread_root_id,
	m.author_tenant_id, m.author_user_id, m.author_workspace_id, m.author_tool, m.body, coalesce(m.client_key, ''),
	m.replies, m.last_reply_at, m.created_at, m.edited_at, m.deleted_at, m.prepared_with, m.reviewed, m.source, m.scheduled,
	m.outsider, m.outsider_id, m.source_id, m.ours, m.quiet, m.outside, m.delivery, m.delivery_error,
	(SELECT json_agg(json_build_object('user', x.user_id, 'workspace', coalesce(x.workspace_id::text, ''), 'handle', x.handle) ORDER BY x.position)
		FROM message_mentions x WHERE x.message_id = m.id),
	(SELECT json_agg(json_build_object('id', f.file_id, 'name', f.name, 'size', f.size, 'type', f.type, 'width', f.width, 'height', f.height) ORDER BY f.position)
		FROM message_files f WHERE f.message_id = m.id)
	FROM messages m WHERE m.tenant_id = $1`

const messageSelect = tenantMessages + ` AND m.room_id = $2`

func scanMessage(row pgx.CollectableRow) (message.Message, error) {
	var m message.Message
	var mentions, files []byte
	if err := row.Scan(&m.ID, &m.Tenant, &m.Room, &m.Seq, &m.Rev, &m.Thread,
		&m.Author.Tenant, &m.Author.User, &m.Author.Workspace, &m.Author.Tool, &m.Body, &m.ClientKey,
		&m.Replies, &m.LastReplyAt, &m.CreatedAt, &m.EditedAt, &m.DeletedAt, &m.PreparedWith, &m.Reviewed, &m.Source, &m.Scheduled,
		&m.Outsider, &m.OutsiderID, &m.Via, &m.Ours, &m.Quiet, &m.Outside, &m.Delivery, &m.DeliveryError, &mentions, &files); err != nil {
		return m, err
	}
	if files != nil {
		if err := json.Unmarshal(files, &m.Files); err != nil {
			return m, err
		}
	}
	if mentions == nil {
		return m, nil
	}
	var stored []struct {
		User      identity.UserID      `json:"user"`
		Workspace identity.WorkspaceID `json:"workspace"`
		Handle    string               `json:"handle"`
	}
	if err := json.Unmarshal(mentions, &stored); err != nil {
		return m, err
	}
	for _, x := range stored {
		m.Mentions = append(m.Mentions, message.Mention{Participant: room.Participant{User: x.User, Workspace: x.Workspace}, Handle: x.Handle})
	}
	return m, nil
}

func (r *Repository) all(ctx context.Context, what, sql string, args ...any) ([]message.Message, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, sql, args...)
	if err != nil {
		return nil, errx.Wrap(err, what, errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, scanMessage)
	return out, errx.Wrap(err, what, errx.TypeInternal)
}

func (r *Repository) one(ctx context.Context, sql string, args ...any) (message.Message, error) {
	found, err := r.all(ctx, "find message", sql, args...)
	if err != nil {
		return message.Message{}, err
	}
	if len(found) == 0 {
		return message.Message{}, errx.NotFound("message not found")
	}
	return found[0], nil
}

// upTo cuts the extra row a query reads to know whether there are more.
func upTo(limit int, found []message.Message) ([]message.Message, bool) {
	if len(found) > limit {
		return found[:limit], true
	}
	return found, false
}

func (r *Repository) exec(ctx context.Context, what, sql string, args ...any) error {
	_, err := database.Q(ctx, r.pool).Exec(ctx, sql, args...)
	return errx.Wrap(err, what, errx.TypeInternal)
}

// Lock implements message.Repository.
func (r *Repository) Lock(ctx context.Context, tenant identity.TenantID, in identity.RoomID) (message.Stream, error) {
	_, err := database.Q(ctx, r.pool).Exec(ctx,
		`INSERT INTO message_streams (room_id, tenant_id) VALUES ($1, $2) ON CONFLICT (room_id) DO NOTHING`, in, tenant)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // the room is gone
		return message.Stream{}, errx.NotFound("conversation not found")
	}
	if err != nil {
		return message.Stream{}, errx.Wrap(err, "open conversation", errx.TypeInternal)
	}
	s, err := r.stream(ctx, tenant, in, ` FOR UPDATE`)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, errx.NotFound("conversation not found")
	}
	return s, errx.Wrap(err, "lock conversation", errx.TypeInternal)
}

// Stream implements message.Repository.
func (r *Repository) Stream(ctx context.Context, tenant identity.TenantID, in identity.RoomID) (message.Stream, error) {
	s, err := r.stream(ctx, tenant, in, "")
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, errx.Wrap(err, "find conversation", errx.TypeInternal)
}

func (r *Repository) stream(ctx context.Context, tenant identity.TenantID, in identity.RoomID, lock string) (message.Stream, error) {
	s := message.Stream{Tenant: tenant, Room: in}
	err := database.Q(ctx, r.pool).QueryRow(ctx,
		`SELECT seq, rev, threads_after FROM message_streams WHERE tenant_id = $1 AND room_id = $2`+lock, tenant, in).Scan(&s.Seq, &s.Rev, &s.ThreadsAfter)
	return s, err
}

// UpdateStream implements message.Repository.
func (r *Repository) UpdateStream(ctx context.Context, s message.Stream) error {
	return r.exec(ctx, "update conversation", `UPDATE message_streams SET seq = $3, rev = $4, threads_after = $5 WHERE tenant_id = $1 AND room_id = $2`,
		s.Tenant, s.Room, s.Seq, s.Rev, s.ThreadsAfter)
}

// Add implements message.Repository.
func (r *Repository) Add(ctx context.Context, m message.Message) error {
	if err := r.exec(ctx, "insert message", `INSERT INTO messages
		(id, tenant_id, room_id, seq, rev, thread_root_id, author_tenant_id, author_user_id, author_workspace_id, author_tool,
		 body, client_key, replies, last_reply_at, created_at, edited_at, deleted_at, prepared_with, reviewed, source, scheduled,
		 outsider, ours, outside, delivery, delivery_error, outsider_id, source_id, quiet)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,nullif($12, ''),$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29)`,
		m.ID, m.Tenant, m.Room, m.Seq, m.Rev, m.Thread, m.Author.Tenant, m.Author.User, m.Author.Workspace, m.Author.Tool,
		m.Body, m.ClientKey, m.Replies, m.LastReplyAt, m.CreatedAt, m.EditedAt, m.DeletedAt, m.PreparedWith, m.Reviewed, m.Source, m.Scheduled,
		m.Outsider, m.Ours, m.Outside, string(m.Delivery), m.DeliveryError, m.OutsiderID, m.Via, m.Quiet); err != nil {
		return err
	}
	for i, f := range m.Files {
		_, err := database.Q(ctx, r.pool).Exec(ctx, `INSERT INTO message_files
			(message_id, tenant_id, position, file_id, name, size, type, width, height) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			m.ID, m.Tenant, i, f.ID, f.Name, f.Size, f.Type, f.Width, f.Height)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == "message_files_file_key" {
			return file.Sent()
		}
		if err != nil {
			return errx.Wrap(err, "insert file of message", errx.TypeInternal)
		}
	}
	return r.addMentions(ctx, m)
}

// Update implements message.Repository.
func (r *Repository) Update(ctx context.Context, m message.Message) error {
	tag, err := database.Q(ctx, r.pool).Exec(ctx, `UPDATE messages
		SET body = $4, rev = $5, replies = $6, last_reply_at = $7, edited_at = $8, deleted_at = $9, delivery = $10, delivery_error = $11
		WHERE tenant_id = $1 AND room_id = $2 AND id = $3`,
		m.Tenant, m.Room, m.ID, m.Body, m.Rev, m.Replies, m.LastReplyAt, m.EditedAt, m.DeletedAt, string(m.Delivery), m.DeliveryError)
	if err != nil {
		return errx.Wrap(err, "update message", errx.TypeInternal)
	}
	if tag.RowsAffected() == 0 {
		return errx.NotFound("message not found")
	}
	if m.DeletedAt != nil {
		if err := r.exec(ctx, "delete files of message", `DELETE FROM message_files WHERE tenant_id = $1 AND message_id = $2`, m.Tenant, m.ID); err != nil {
			return err
		}
	}
	if err := r.exec(ctx, "delete mentions", `DELETE FROM message_mentions WHERE tenant_id = $1 AND message_id = $2`, m.Tenant, m.ID); err != nil {
		return err
	}
	return r.addMentions(ctx, m)
}

func (r *Repository) addMentions(ctx context.Context, m message.Message) error {
	for i, x := range m.Mentions {
		if err := r.exec(ctx, "insert mention", `INSERT INTO message_mentions
			(message_id, tenant_id, position, user_id, workspace_id, handle) VALUES ($1,$2,$3,$4,$5,$6)`,
			m.ID, m.Tenant, i, x.User, x.Workspace, x.Handle); err != nil {
			return err
		}
	}
	return nil
}

// Find implements message.Repository.
func (r *Repository) Find(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID) (message.Message, error) {
	return r.one(ctx, messageSelect+` AND m.id = $3`, tenant, in, id)
}

// FindByFile implements message.Repository.
func (r *Repository) FindByFile(ctx context.Context, tenant identity.TenantID, id identity.FileID) (message.Message, error) {
	return r.one(ctx, tenantMessages+` AND m.id = (SELECT message_id FROM message_files WHERE tenant_id = $1 AND file_id = $2)`, tenant, id)
}

// FindMany implements message.Repository.
func (r *Repository) FindMany(ctx context.Context, tenant identity.TenantID, ids []identity.MessageID) ([]message.Message, error) {
	return r.all(ctx, "find messages", tenantMessages+` AND m.id = ANY($2::uuid[])`, tenant, identity.Strings(ids))
}

// FindByKey implements message.Repository.
func (r *Repository) FindByKey(ctx context.Context, tenant identity.TenantID, in identity.RoomID, who room.Participant, key string) (message.Message, error) {
	return r.one(ctx, messageSelect+` AND m.author_user_id = $3 AND m.author_workspace_id IS NOT DISTINCT FROM $4::uuid AND m.client_key = $5`,
		tenant, in, who.User, who.Workspace, key)
}

// List implements message.Repository.
func (r *Repository) List(ctx context.Context, tenant identity.TenantID, in identity.RoomID, x message.Range) ([]message.Message, bool, error) {
	const before = ` AND ($3::bigint = 0 OR m.seq < $3) `
	filter, args := `AND m.thread_root_id IS NULL`, []any{tenant, in, x.Before, x.Limit + 1}
	switch {
	case !x.Thread.IsZero():
		filter, args = `AND m.thread_root_id = $5`, append(args, x.Thread)
	case x.Files:
		filter = ``
	}
	if x.Files {
		filter += ` AND EXISTS (SELECT 1 FROM message_files f WHERE f.message_id = m.id)`
	}
	found, err := r.all(ctx, "list messages", messageSelect+before+filter+` ORDER BY m.seq DESC LIMIT $4`, args...)
	if err != nil {
		return nil, false, err
	}
	found, more := upTo(x.Limit, found)
	slices.Reverse(found)
	return found, more, nil
}

// TookPart implements message.Repository.
func (r *Repository) TookPart(ctx context.Context, m message.Message, agents []identity.WorkspaceID) ([]identity.WorkspaceID, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT a.id FROM unnest($5::uuid[]) AS a(id) WHERE EXISTS (
		SELECT 1 FROM messages m WHERE m.tenant_id = $1 AND m.room_id = $2 AND (m.id = $3 OR m.thread_root_id = $3) AND m.seq < $4 AND m.deleted_at IS NULL
			AND (m.author_workspace_id = a.id OR EXISTS (SELECT 1 FROM message_mentions x WHERE x.message_id = m.id AND x.workspace_id = a.id)))`,
		m.Tenant, m.Room, m.Thread, m.Seq, identity.Strings(agents))
	if err != nil {
		return nil, errx.Wrap(err, "find who is in a thread", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[identity.WorkspaceID])
	return out, errx.Wrap(err, "find who is in a thread", errx.TypeInternal)
}

// Outsiders implements message.Repository.
func (r *Repository) Outsiders(ctx context.Context, tenant identity.TenantID, thread identity.MessageID) ([]message.Outsider, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT source_id, outsider_id, (array_agg(outsider ORDER BY seq DESC))[1] FROM messages
		WHERE tenant_id = $1 AND (id = $2 OR thread_root_id = $2) AND outsider <> '' AND NOT ours
		GROUP BY source_id, outsider_id ORDER BY min(seq)`, tenant, thread)
	if err != nil {
		return nil, errx.Wrap(err, "find who is outside", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message.Outsider])
	return out, errx.Wrap(err, "find who is outside", errx.TypeInternal)
}

// Changes implements message.Repository.
func (r *Repository) Changes(ctx context.Context, tenant identity.TenantID, in identity.RoomID, after int64, limit int) ([]message.Message, bool, error) {
	found, err := r.all(ctx, "list changes", messageSelect+` AND m.rev > $3 ORDER BY m.rev LIMIT $4`, tenant, in, after, limit+1)
	if err != nil {
		return nil, false, err
	}
	found, more := upTo(limit, found)
	return found, more, nil
}

// Exchanges implements message.Repository. A deleted message still says who
// asked, but one with nothing else left is not an exchange.
func (r *Repository) Exchanges(ctx context.Context, tenant identity.TenantID, reader identity.UserID, rooms []identity.RoomID, page query.Pagination) ([]message.Exchange, bool, error) {
	page = page.Normalize()
	rows, err := database.Q(ctx, r.pool).Query(ctx, `WITH said AS (
			SELECT m.*, CASE WHEN coalesce(q.seq, m.seq) > s.threads_after THEN coalesce(q.id, m.id) END AS root,
				m.author_workspace_id IS NULL AND m.author_user_id <> $2 AND m.seq > coalesce(r.seq, 0) AS unread
			FROM messages m
			JOIN message_streams s ON s.tenant_id = $1 AND s.room_id = m.room_id
			LEFT JOIN messages q ON q.tenant_id = $1 AND q.id = m.thread_root_id
			LEFT JOIN message_reads r ON r.tenant_id = $1 AND r.room_id = m.room_id AND r.user_id = $2
			WHERE m.tenant_id = $1 AND m.room_id = ANY($3::uuid[]))
		SELECT room_id, root, (array_agg(author_user_id ORDER BY seq))[1], (array_agg(author_workspace_id ORDER BY seq))[1],
			count(*) FILTER (WHERE deleted_at IS NULL),
			count(DISTINCT author_workspace_id) FILTER (WHERE deleted_at IS NULL),
			coalesce(bool_or(unread) FILTER (WHERE deleted_at IS NULL), false),
			CASE WHEN root IS NULL THEN max(created_at) ELSE min(created_at) END AS at, max(created_at)
		FROM said GROUP BY room_id, root HAVING bool_or(deleted_at IS NULL)
		ORDER BY at DESC, room_id, root LIMIT $4 OFFSET $5`,
		tenant, reader, identity.Strings(rooms), page.Limit+1, page.Offset)
	if err != nil {
		return nil, false, errx.Wrap(err, "list exchanges", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (message.Exchange, error) {
		var x message.Exchange
		var agents int
		err := row.Scan(&x.Room, &x.Root, &x.From.User, &x.From.Workspace, &x.Messages, &agents, &x.Unread, &x.At, &x.LastAt)
		x.Answered = agents > 1 || agents == 1 && x.From.Workspace.IsZero()
		return x, err
	})
	if err != nil {
		return nil, false, errx.Wrap(err, "list exchanges", errx.TypeInternal)
	}
	if len(out) > page.Limit {
		return out[:page.Limit], true, nil
	}
	return out, false, nil
}

// MarkRead implements message.Repository.
func (r *Repository) MarkRead(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, seq int64) error {
	return r.exec(ctx, "mark read", `INSERT INTO message_reads (room_id, tenant_id, user_id, seq)
		SELECT room_id, tenant_id, $3, least($4, seq) FROM message_streams WHERE tenant_id = $1 AND room_id = $2
		ON CONFLICT (room_id, user_id) DO UPDATE SET seq = greatest(message_reads.seq, excluded.seq)`, tenant, in, user, seq)
}

// ReadUpTo implements message.Repository.
func (r *Repository) ReadUpTo(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID) (int64, error) {
	var seq int64
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT coalesce(max(seq), 0) FROM message_reads WHERE tenant_id = $1 AND room_id = $2 AND user_id = $3`,
		tenant, in, user).Scan(&seq)
	return seq, errx.Wrap(err, "find what was read", errx.TypeInternal)
}

// Unread implements message.Repository.
func (r *Repository) Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership) ([]message.Unread, error) {
	ids, since, people := make([]identity.RoomID, len(rooms)), make([]time.Time, len(rooms)), make([]bool, len(rooms))
	for i, x := range rooms {
		ids[i], since[i], people[i] = x.Room, x.Since, x.OnlyPeople
	}
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT m.room_id, count(*), count(*) FILTER (WHERE EXISTS (
			SELECT 1 FROM message_mentions x WHERE x.message_id = m.id AND x.user_id = $2 AND x.workspace_id IS NULL))
		FROM unnest($3::uuid[], $4::timestamptz[], $5::boolean[]) AS joined(room_id, since, only_people)
		LEFT JOIN message_reads r ON r.tenant_id = $1 AND r.room_id = joined.room_id AND r.user_id = $2
		JOIN messages m ON m.room_id = joined.room_id AND m.seq > coalesce(r.seq, 0) AND m.created_at > joined.since
		WHERE m.tenant_id = $1 AND m.deleted_at IS NULL AND NOT (m.author_user_id = $2 AND m.author_workspace_id IS NULL AND m.source = '')
			AND NOT (joined.only_people AND m.author_workspace_id IS NOT NULL)
		GROUP BY m.room_id ORDER BY m.room_id`, tenant, user, identity.Strings(ids), since, people)
	if err != nil {
		return nil, errx.Wrap(err, "count unread", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message.Unread])
	return out, errx.Wrap(err, "count unread", errx.TypeInternal)
}
