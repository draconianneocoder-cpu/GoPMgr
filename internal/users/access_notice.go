// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Telling users about administrator access (ADR-004 decision 2). Each
// admin_access event is shown to the account it names at sign-in until the
// user acknowledges it; access_notices keeps the newest event id they have
// acknowledged. account_events ids come from AUTOINCREMENT, so a later
// access always has a higher id and is never counted as already seen.
//
// A new administrator key made without the old one (ADR-005 part 3c) is
// shown the same way: its escrow_key_new event on each other account. The
// one on the super administrator who made it (actor = username) is their
// own record, not a notice.

// A recovery-code notice (AccountAdminCodesNotice) tells a user an
// administrator created their account before first sign-in replaced its
// key, so its recovery codes may be the administrator's (first_sign_in.go).
//
// noticeFilter selects the events shown in an account's sign-in notice;
// noticeArgs are its parameters.
const noticeFilter = `(action IN (?, ?) OR (action = ? AND actor <> username))`

var noticeArgs = []any{AccountAdminAccess, AccountAdminCodesNotice, AccountEscrowKeyNew}

// sinceAccountFilter keeps the events of the account that now holds a
// name: one recorded before the name's latest deletion belonged to an
// earlier account, since a deleted account's name can be reused. Its
// parameters are the username and AccountPurged.
const sinceAccountFilter = `id > COALESCE((SELECT MAX(p.id) FROM account_events p WHERE p.username = ? AND p.action = ?), 0)`

// ErrAcknowledgeUnknownAccess is returned when an acknowledgement names an
// access newer than any recorded for the account.
var ErrAcknowledgeUnknownAccess = errors.New("users: no such access to acknowledge")

// AccessHistory returns every recorded administrator access to username's
// data, newest first, since the account was created under that name.
func (s *Store) AccessHistory(username string) ([]AccountEvent, error) {
	rows, err := s.conn.Query(
		`SELECT id, occurred_at, actor, username, action, detail FROM account_events
		 WHERE username = ? AND action = ? AND `+sinceAccountFilter+` ORDER BY id DESC`,
		username, AccountAdminAccess, username, AccountPurged)
	if err != nil {
		return nil, fmt.Errorf("users: read access history: %w", err)
	}
	return scanAccountEvents(rows)
}

// UnreadAccessNotices returns the administrator accesses to username's data,
// and the new administrator keys made because nobody held the old one, that
// username has not acknowledged, newest first.
func (s *Store) UnreadAccessNotices(username string) ([]AccountEvent, error) {
	rows, err := s.conn.Query(
		`SELECT id, occurred_at, actor, username, action, detail FROM account_events
		 WHERE username = ? AND `+noticeFilter+` AND `+sinceAccountFilter+`
		   AND id > COALESCE((SELECT acknowledged_through FROM access_notices WHERE username = ?), 0)
		 ORDER BY id DESC`,
		append(append([]any{username}, noticeArgs...), username, AccountPurged, username)...)
	if err != nil {
		return nil, fmt.Errorf("users: read access notices: %w", err)
	}
	return scanAccountEvents(rows)
}

// AcknowledgeAccessNotices records that username has read their sign-in
// notice up to and including event throughID, the newest one they were
// shown; one recorded after that stays unread. The acknowledgement is
// recorded as access_notice_read. throughID must name an event in
// username's notice (ErrAcknowledgeUnknownAccess otherwise); the mark never
// moves back, and acknowledging nothing new records nothing.
func (s *Store) AcknowledgeAccessNotices(username string, throughID int64) error {
	return s.inWriteTx("access notice", func(ctx context.Context, q accountWriter) error {
		var exists int
		if err := q.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM account_events WHERE id = ? AND username = ? AND `+noticeFilter+` AND `+sinceAccountFilter,
			append(append([]any{throughID, username}, noticeArgs...), username, AccountPurged)...).Scan(&exists); err != nil {
			return fmt.Errorf("users: read access: %w", err)
		}
		if exists == 0 {
			return ErrAcknowledgeUnknownAccess
		}
		var current int64
		err := q.QueryRowContext(ctx, `SELECT acknowledged_through FROM access_notices WHERE username = ?`, username).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("users: read access notice: %w", err)
		}
		if throughID <= current {
			return nil
		}
		var accesses, keys, codes int
		args := append([]any{AccountAdminAccess, AccountEscrowKeyNew, AccountAdminCodesNotice, username}, noticeArgs...)
		if err := q.QueryRowContext(ctx,
			`SELECT COUNT(*) FILTER (WHERE action = ?), COUNT(*) FILTER (WHERE action = ?), COUNT(*) FILTER (WHERE action = ?)
			 FROM account_events WHERE username = ? AND `+noticeFilter+` AND `+sinceAccountFilter+` AND id > ? AND id <= ?`,
			append(args, username, AccountPurged, current, throughID)...).Scan(&accesses, &keys, &codes); err != nil {
			return fmt.Errorf("users: count notices: %w", err)
		}
		if _, err := q.ExecContext(ctx,
			`INSERT INTO access_notices (username, acknowledged_through) VALUES (?, ?)
			 ON CONFLICT(username) DO UPDATE SET acknowledged_through = excluded.acknowledged_through`,
			username, throughID); err != nil {
			return fmt.Errorf("users: store access notice: %w", err)
		}
		return recordAccountEvent(ctx, q, username, username, AccountAccessNoticeRead, noticeReadDetail(accesses, keys, codes))
	})
}

// noticeReadDetail says what an acknowledged notice held, for example
// "2 accesses" or "1 access and 1 new administrator key".
func noticeReadDetail(accesses, keys, codes int) string {
	var parts []string
	switch {
	case accesses == 1:
		parts = append(parts, "1 access")
	case accesses > 1:
		parts = append(parts, fmt.Sprintf("%d accesses", accesses))
	}
	switch {
	case keys == 1:
		parts = append(parts, "1 new administrator key")
	case keys > 1:
		parts = append(parts, fmt.Sprintf("%d new administrator keys", keys))
	}
	// Recorded at most once per account.
	if codes > 0 {
		parts = append(parts, "the recovery code notice")
	}
	return strings.Join(parts, " and ")
}
