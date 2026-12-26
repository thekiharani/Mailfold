package store

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"

	"golang.org/x/oauth2"
)

// UpgradeEncryption upgrades legacy rows before the HTTP server or sync workers
// start. Small transactions bound memory and allow a restart to resume safely.
func (t *Tokens) UpgradeEncryption(ctx context.Context) error {
	legacy := []struct {
		kind, selectRows, updateRow string
	}{
		{"token", `SELECT t.id, a.email, '', t.token_ciphertext
			FROM account_tokens t JOIN accounts a ON a.id = t.account_id
			WHERE t.id > $1 AND t.token_ciphertext NOT LIKE 'enc:v2:%'
			ORDER BY t.id LIMIT 64 FOR UPDATE OF t`,
			`UPDATE account_tokens SET token_ciphertext = $2 WHERE id = $1`},
		{"body", `SELECT m.id, a.email, m.provider_message_id, m.body::text
			FROM mail_messages m JOIN accounts a ON a.id = m.account_id
			WHERE m.id > $1 AND m.body IS NOT NULL AND m.body::text NOT LIKE '"enc:v2:%'
			ORDER BY m.id LIMIT 64 FOR UPDATE OF m`,
			`UPDATE mail_messages SET body = $2::jsonb WHERE id = $1`},
		{"insights", `SELECT t.id, a.email, t.provider_thread_id, t.ai_insights::text
			FROM mail_threads t JOIN accounts a ON a.id = t.account_id
			WHERE t.id > $1 AND t.ai_insights <> '{}'::jsonb AND t.ai_insights::text NOT LIKE '"enc:v2:%'
			ORDER BY t.id LIMIT 64 FOR UPDATE OF t`,
			`UPDATE mail_threads SET ai_insights = $2::jsonb WHERE id = $1`},
	}
	for _, data := range legacy {
		after := "00000000-0000-0000-0000-000000000000"
		for {
			next, err := t.upgradeBatch(ctx, data.kind, data.selectRows, data.updateRow, after)
			if err != nil {
				return fmt.Errorf("upgrade %s encryption: %w", data.kind, err)
			}
			if next == "" {
				break
			}
			after = next
		}
	}
	return nil
}

func (t *Tokens) upgradeBatch(ctx context.Context, kind, query, update, after string) (string, error) {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, query, after)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type change struct{ id, value string }
	var changes []change
	for rows.Next() {
		var id, email, providerID, raw string
		if err := rows.Scan(&id, &email, &providerID, &raw); err != nil {
			return "", err
		}
		var encrypted string
		if kind == "token" {
			encrypted, err = t.upgradeToken(raw, email)
		} else {
			encrypted, err = t.sealer.sealJSON(raw, kind+":"+email+"\x00"+providerID)
		}
		if err != nil {
			return "", err
		}
		changes = append(changes, change{id, encrypted})
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "", nil
	}
	for _, c := range changes {
		if _, err := tx.ExecContext(ctx, update, c.id, c.value); err != nil {
			return "", err
		}
	}
	return changes[len(changes)-1].id, tx.Commit()
}

func (t *Tokens) upgradeToken(raw, email string) (string, error) {
	plain := []byte(raw)
	if encoded, ok := strings.CutPrefix(raw, legacyPrefix); ok {
		var err error
		plain, err = t.sealer.decrypt(encoded, nil)
		if err != nil {
			return "", err
		}
	}
	var token oauth2.Token
	if err := json.Unmarshal(plain, &token); err != nil {
		return "", err
	}
	return t.sealer.seal(plain, "token:"+email)
}
