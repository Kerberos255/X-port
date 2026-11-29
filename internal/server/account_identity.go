package server

import (
	"errors"
	"net/http"

	"github.com/Kerberos255/X-port/internal/service"
)

// The panel sends this optional precondition from the account originally
// selected. Existing API clients may omit it. This is identity, not a revision.
const accountIdentityHeader = "X-Xport-Account-Identity"

func writeAccountMutationError(w http.ResponseWriter, err error, fallback int) {
	if errors.Is(err, service.ErrAccountIdentityChanged) {
		fallback = http.StatusPreconditionFailed
	}
	writeError(w, fallback, err.Error())
}
