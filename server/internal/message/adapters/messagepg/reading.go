package messagepg

import (
	"context"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/database"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/query"
	"github.com/jackc/pgx/v5"
)

// The queries below take the tenant in $1, the reader in $2 and their rooms in
// $3 to $6, and share these pieces. In them j is a room, r how far it was read,
// m a message, q the one that began a thread and t how far that was read.
const (
	joined = `unnest($3::uuid[], $4::timestamptz[], $5::boolean[], $6::boolean[]) AS j(room_id, since, only_people, direct)
		LEFT JOIN message_reads r ON r.tenant_id = $1 AND r.room_id = j.room_id AND r.user_id = $2`
	// What someone else said since the reader is there.
	news = `m.tenant_id = $1 AND m.deleted_at IS NULL AND m.created_at > j.since
		AND NOT (m.author_user_id = $2 AND m.author_workspace_id IS NULL AND m.source = '')
		AND NOT (j.only_people AND m.author_workspace_id IS NOT NULL)`
	// A mention is read with the room, or when all the activity was at once.
	mentionRead = `greatest(r.seq, r.threads_seq, 0)`
	callsReader = `EXISTS (SELECT 1 FROM message_mentions x WHERE x.message_id = m.id AND x.user_id = $2 AND x.workspace_id IS NULL)`
	threadRead  = `CASE WHEN j.only_people THEN coalesce(r.seq, 0) ELSE greatest(r.threads_seq, t.seq, 0) END`
	ofReader    = `(j.direct OR q.source <> '' OR EXISTS (SELECT 1 FROM messages x
		WHERE x.tenant_id = $1 AND (x.id = q.id OR x.thread_root_id = q.id) AND (x.author_user_id = $2
			OR EXISTS (SELECT 1 FROM message_mentions c WHERE c.message_id = x.id AND c.user_id = $2))))`
)

func membershipArgs(tenant identity.TenantID, user identity.UserID, rooms []message.Membership, more ...any) []any {
	ids, since := make([]identity.RoomID, len(rooms)), make([]time.Time, len(rooms))
	people, direct := make([]bool, len(rooms)), make([]bool, len(rooms))
	for i, x := range rooms {
		ids[i], since[i], people[i], direct[i] = x.Room, x.Since, x.OnlyPeople, x.Direct
	}
	return append([]any{tenant, user, identity.Strings(ids), since, people, direct}, more...)
}

// MarkRead implements message.Repository.
func (r *Repository) MarkRead(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, read message.Read) error {
	if read.Thread.IsZero() {
		return r.exec(ctx, "mark read", `INSERT INTO message_reads (room_id, tenant_id, user_id, seq)
			SELECT room_id, tenant_id, $3, least($4, seq) FROM message_streams WHERE tenant_id = $1 AND room_id = $2
			ON CONFLICT (room_id, user_id) DO UPDATE SET seq = greatest(message_reads.seq, excluded.seq)`, tenant, in, user, read.Seq)
	}
	return r.exec(ctx, "mark thread read", `INSERT INTO thread_reads (thread_id, tenant_id, user_id, seq)
		SELECT m.id, m.tenant_id, $3, least($4, s.seq) FROM messages m JOIN message_streams s ON s.room_id = m.room_id
			WHERE m.tenant_id = $1 AND m.room_id = $2 AND m.id = $5
		ON CONFLICT (thread_id, user_id) DO UPDATE SET seq = greatest(thread_reads.seq, excluded.seq)`, tenant, in, user, read.Seq, read.Thread)
}

// MarkActivityRead implements message.Repository.
func (r *Repository) MarkActivityRead(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID, user identity.UserID) error {
	return r.exec(ctx, "mark activity read", `INSERT INTO message_reads (room_id, tenant_id, user_id, seq, threads_seq)
		SELECT room_id, tenant_id, $3, 0, seq FROM message_streams WHERE tenant_id = $1 AND room_id = ANY($2::uuid[])
		ON CONFLICT (room_id, user_id) DO UPDATE SET threads_seq = greatest(message_reads.threads_seq, excluded.threads_seq)`,
		tenant, identity.Strings(rooms), user)
}

// ReadUpTo implements message.Repository.
func (r *Repository) ReadUpTo(ctx context.Context, tenant identity.TenantID, in identity.RoomID, user identity.UserID, thread identity.MessageID) (int64, error) {
	var seq int64
	err := database.Q(ctx, r.pool).QueryRow(ctx, `SELECT greatest(0,
			(SELECT CASE WHEN $4::uuid IS NULL THEN seq ELSE threads_seq END FROM message_reads WHERE tenant_id = $1 AND room_id = $2 AND user_id = $3),
			(SELECT seq FROM thread_reads WHERE tenant_id = $1 AND thread_id = $4 AND user_id = $3))`,
		tenant, in, user, thread).Scan(&seq)
	return seq, errx.Wrap(err, "find what was read", errx.TypeInternal)
}

// Latest implements message.Repository.
func (r *Repository) Latest(ctx context.Context, tenant identity.TenantID, rooms []identity.RoomID) ([]message.Message, error) {
	return r.all(ctx, "find the last messages", tenantMessages+` AND m.id IN (
			SELECT l.id FROM unnest($2::uuid[]) AS j(room_id) CROSS JOIN LATERAL (
				SELECT x.id FROM messages x WHERE x.tenant_id = $1 AND x.room_id = j.room_id AND x.deleted_at IS NULL
				ORDER BY x.seq DESC LIMIT 1) l)
		ORDER BY m.created_at DESC, m.id`, tenant, identity.Strings(rooms))
}

// Unread implements message.Repository.
func (r *Repository) Unread(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership) ([]message.Unread, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `WITH outside AS (
			SELECT j.room_id, count(*) AS messages,
				count(*) FILTER (WHERE NOT j.direct AND m.seq > `+mentionRead+` AND `+callsReader+`) AS mentions
			FROM `+joined+` JOIN messages m ON m.room_id = j.room_id AND m.seq > coalesce(r.seq, 0) AND (m.thread_root_id IS NULL OR j.only_people)
			WHERE `+news+` GROUP BY j.room_id),
		threads AS (
			SELECT j.room_id, count(*) AS replies
			FROM `+joined+` JOIN messages q ON q.tenant_id = $1 AND q.room_id = j.room_id AND q.replies > 0 AND q.last_reply_at > j.since
			LEFT JOIN thread_reads t ON t.thread_id = q.id AND t.user_id = $2
			JOIN messages m ON m.thread_root_id = q.id AND m.seq > `+threadRead+`
			WHERE NOT j.only_people AND `+news+` AND `+ofReader+` GROUP BY j.room_id)
		SELECT room_id, coalesce(messages, 0), coalesce(mentions, 0), coalesce(replies, 0)
		FROM outside FULL JOIN threads USING (room_id) ORDER BY room_id`, membershipArgs(tenant, user, rooms)...)
	if err != nil {
		return nil, errx.Wrap(err, "count unread", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message.Unread])
	return out, errx.Wrap(err, "count unread", errx.TypeInternal)
}

// Activity implements message.Repository.
func (r *Repository) Activity(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership, kind message.ActivityKind, page query.Pagination) ([]message.Activity, bool, error) {
	page = page.Normalize()
	rows, err := database.Q(ctx, r.pool).Query(ctx, `SELECT kind, id, unread FROM (
			SELECT 'thread' AS kind, q.id, q.last_reply_at AS at, false AS unread
			FROM `+joined+` JOIN messages q ON q.tenant_id = $1 AND q.room_id = j.room_id AND q.replies > 0
			WHERE $7 <> 'mention' AND `+ofReader+`
			UNION ALL
			SELECT 'mention', m.id, m.created_at, m.seq > CASE WHEN m.thread_root_id IS NULL THEN `+mentionRead+` ELSE `+threadRead+` END
			FROM `+joined+` JOIN messages m ON m.room_id = j.room_id AND `+news+`
			LEFT JOIN thread_reads t ON t.thread_id = m.thread_root_id AND t.user_id = $2
			WHERE $7 <> 'thread' AND NOT j.direct AND ($7 = 'mention' OR m.thread_root_id IS NULL)
				AND m.id IN (SELECT message_id FROM message_mentions WHERE user_id = $2 AND workspace_id IS NULL)) AS found
		ORDER BY at DESC, id, kind LIMIT $8 OFFSET $9`, membershipArgs(tenant, user, rooms, string(kind), page.Limit+1, page.Offset)...)
	if err != nil {
		return nil, false, errx.Wrap(err, "list activity", errx.TypeInternal)
	}
	type item struct {
		Kind   message.ActivityKind
		ID     identity.MessageID
		Unread bool
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return nil, false, errx.Wrap(err, "list activity", errx.TypeInternal)
	}
	more := len(found) > page.Limit
	found = found[:min(page.Limit, len(found))]
	ids := make([]identity.MessageID, len(found))
	for i, x := range found {
		ids[i] = x.ID
	}
	said, err := r.FindMany(ctx, tenant, ids)
	if err != nil {
		return nil, false, err
	}
	byID := map[identity.MessageID]message.Message{}
	for _, m := range said {
		byID[m.ID] = m
	}
	out := []message.Activity{}
	for _, x := range found {
		if m, ok := byID[x.ID]; ok { // the room may have been deleted meanwhile
			out = append(out, message.Activity{Kind: x.Kind, Message: m, Unread: x.Unread})
		}
	}
	return out, more, nil
}

// SumUp implements message.Repository.
func (r *Repository) SumUp(ctx context.Context, tenant identity.TenantID, user identity.UserID, rooms []message.Membership, roots []identity.MessageID) ([]message.ThreadSum, error) {
	rows, err := database.Q(ctx, r.pool).Query(ctx, `WITH said AS (
			SELECT m.thread_root_id AS root, m.id, m.seq, m.seq > `+threadRead+` AND `+news+` AS unread,
				row_number() OVER (PARTITION BY m.thread_root_id, m.author_user_id, m.author_workspace_id, m.source, m.outsider, m.outsider_id
					ORDER BY m.seq DESC) AS nth
			FROM `+joined+` JOIN messages m ON m.tenant_id = $1 AND m.room_id = j.room_id AND m.thread_root_id = ANY($7::uuid[]) AND m.deleted_at IS NULL
			LEFT JOIN thread_reads t ON t.thread_id = m.thread_root_id AND t.user_id = $2)
		SELECT root, (array_agg(id::text ORDER BY seq DESC) FILTER (WHERE nth = 1))[1:$8], count(*) FILTER (WHERE unread)
		FROM said GROUP BY root ORDER BY root`, membershipArgs(tenant, user, rooms, identity.Strings(roots), message.MaxTalkAuthors)...)
	if err != nil {
		return nil, errx.Wrap(err, "sum up threads", errx.TypeInternal)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (message.ThreadSum, error) {
		var t message.ThreadSum
		var last []string
		if err := row.Scan(&t.Root, &last, &t.Unread); err != nil {
			return t, err
		}
		for _, raw := range last {
			id, err := identity.ParseMessageID(raw)
			if err != nil {
				return t, err
			}
			t.Last = append(t.Last, id)
		}
		return t, nil
	})
	return out, errx.Wrap(err, "sum up threads", errx.TypeInternal)
}
