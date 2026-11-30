package auth

import "golang.org/x/crypto/bcrypt"

// X-port generates cost-10 hashes. Accept reasonably costlier imported hashes
// but cap synchronous login work, which cannot be canceled mid-bcrypt.
const MaxPasswordHashCost = 12

func PasswordHashCostTooHigh(hash string) bool {
	cost, err := bcrypt.Cost([]byte(hash))
	return err == nil && cost > MaxPasswordHashCost
}
