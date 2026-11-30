package store

import (
	"context"

	"github.com/Kerberos255/X-port/internal/model"
)

// This is local runtime state, not backup data. Triggers make the revision
// advance in the same transaction as every admin write, including CLI and
// restore, even when old credentials are later restored unchanged.
const credentialRevisionSchema = `
CREATE TABLE IF NOT EXISTS credential_revision (
    id INTEGER PRIMARY KEY CHECK (id=1),
    revision INTEGER NOT NULL
);
INSERT OR IGNORE INTO credential_revision(id, revision) VALUES (1, 1);
CREATE TRIGGER IF NOT EXISTS credential_revision_insert AFTER INSERT ON admins BEGIN
    UPDATE credential_revision SET revision=revision+1 WHERE id=1;
END;
CREATE TRIGGER IF NOT EXISTS credential_revision_update AFTER UPDATE OF username, password_hash ON admins BEGIN
    UPDATE credential_revision SET revision=revision+1 WHERE id=1;
END;
CREATE TRIGGER IF NOT EXISTS credential_revision_delete AFTER DELETE ON admins BEGIN
    UPDATE credential_revision SET revision=revision+1 WHERE id=1;
END;`

const credentialRevisionQuery = `SELECT revision FROM credential_revision WHERE id=1`

func (s *Store) CredentialRevision(ctx context.Context) (int64, error) {
	var revision int64
	err := s.db.QueryRowContext(ctx, credentialRevisionQuery).Scan(&revision)
	return revision, err
}

func (s *Store) AdminForLogin(ctx context.Context, username string) (model.Admin, int64, error) {
	var a model.Admin
	var revision int64
	err := s.db.QueryRowContext(ctx, `SELECT username,password_hash,(`+credentialRevisionQuery+`)
		FROM admins WHERE username=?`, username).Scan(&a.Username, &a.PasswordHash, &revision)
	return a, revision, err
}
