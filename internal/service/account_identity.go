package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/Kerberos255/X-port/internal/model"
)

// ErrAccountIdentityChanged means a stale panel action did not apply.
var ErrAccountIdentityChanged = errors.New("账号已不存在或已被替换，请刷新列表后重试")

var errAccountNotFound = errors.New("account not found")

// accountIdentity identifies the logical account, not its quota counters or
// editable values. TrafficKey is intentionally not exposed to clients.
func accountIdentity(a model.Account) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(a.ID, 10) + ":" +
		strconv.FormatInt(a.CreatedAt, 10) + ":" + a.TrafficKey))
	return hex.EncodeToString(sum[:])
}

func accountMutationIndex(accounts []model.Account, id int64, expected []string) (int, error) {
	idx := indexID(accounts, id)
	if len(expected) > 0 && expected[0] != "" &&
		(idx < 0 || accountIdentity(accounts[idx]) != expected[0]) {
		return -1, ErrAccountIdentityChanged
	}
	if idx < 0 {
		return -1, errAccountNotFound
	}
	return idx, nil
}
