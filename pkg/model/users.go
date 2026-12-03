package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/uptrace/bun"
)

// ProfileVisibility is the Postgres enum profile_visibility.
type ProfileVisibility string

// The values of ProfileVisibility.
const (
	ProfileVisibilityConnections     ProfileVisibility = "connections"
	ProfileVisibilityRegisteredUsers ProfileVisibility = "registered_users"
	ProfileVisibilityPublic          ProfileVisibility = "public"
)

// AllProfileVisibility returns every value of ProfileVisibility, in the enum's order.
func AllProfileVisibility() []ProfileVisibility {
	return []ProfileVisibility{ProfileVisibilityConnections, ProfileVisibilityRegisteredUsers, ProfileVisibilityPublic}
}

// IsValid reports an error when e is not a value of ProfileVisibility.
func (e ProfileVisibility) IsValid() error {
	if !slices.Contains(AllProfileVisibility(), e) {
		return fmt.Errorf("enum ProfileVisibility: %q is not valid", string(e))
	}

	return nil
}

func (e ProfileVisibility) String() string {
	return string(e)
}

// LoginAttempt is a row of login_attempts.
type LoginAttempt struct {
	bun.BaseModel `bun:"table:login_attempts"`

	ID         string     `bun:"id,pk"`
	UserID     *string    `bun:"user_id"`
	CodeHash   *string    `bun:"code_hash"`
	ReturnURL  string     `bun:"return_url,default:''"`
	WrongTries int        `bun:"wrong_tries,default:0"`
	ExpiresAt  time.Time  `bun:"expires_at"`
	UsedAt     *time.Time `bun:"used_at"`
	CreatedAt  time.Time  `bun:"created_at,default:now()"`
	UpdatedAt  time.Time  `bun:"updated_at,default:now()"`

	User *User `bun:"rel:belongs-to,join:user_id=id"`
}

// BeforeAppendModel stamps the row's timestamps on insert and update.
func (m *LoginAttempt) BeforeAppendModel(_ context.Context, query bun.Query) error {
	if m != nil {
		stampTimes(query, &m.CreatedAt, &m.UpdatedAt)
	}

	return nil
}

// User is a row of users.
type User struct {
	bun.BaseModel `bun:"table:users"`

	ID                string            `bun:"id,pk"`
	Email             string            `bun:"email"`
	CreatedAt         *time.Time        `bun:"created_at,default:now()"`
	UpdatedAt         *time.Time        `bun:"updated_at,default:now()"`
	Timezone          string            `bun:"timezone"`
	EmailConfirmedAt  *time.Time        `bun:"email_confirmed_at"`
	EmailConfirmSeed  *string           `bun:"email_confirm_seed"`
	SignupAttribution *string           `bun:"signup_attribution"`
	Pwdhash           *string           `bun:"pwdhash"`
	Username          string            `bun:"username"`
	ProfileVisibility ProfileVisibility `bun:"profile_visibility,default:'registered_users'"`
	EmailCanonical    string            `bun:"email_canonical"`

	EmailSubscriptionsEnabled bool `bun:"email_subscriptions_enabled,default:false"`

	// AvatarUploadID is the media upload of the profile picture, nil without
	// one. Its file is AvatarFname.
	AvatarUploadID *string `bun:"avatar_upload_id"`
}

// AvatarFname is the file name of the user's profile picture, empty without
// one. The crop step always stores it as JPEG.
func (m *User) AvatarFname() string {
	if m == nil || m.AvatarUploadID == nil {
		return ""
	}

	return *m.AvatarUploadID + ".jpg"
}

// BeforeAppendModel stamps the row's timestamps on insert and update.
func (m *User) BeforeAppendModel(_ context.Context, query bun.Query) error {
	if m != nil {
		stampTimes(query, &m.CreatedAt, &m.UpdatedAt)
	}

	return nil
}

// APIKeyScope is what an API key may do.
type APIKeyScope string

// The values of APIKeyScope.
const (
	// APIKeyScopeFull opens the whole API.
	APIKeyScopeFull APIKeyScope = "full"
	// APIKeyScopeNotes only creates and reads notes.
	APIKeyScopeNotes APIKeyScope = "notes"
)

// UserAPIKey is a row of user_api_keys. The key itself is never stored:
// KeyHash is HashAPIKey of it.
type UserAPIKey struct {
	bun.BaseModel `bun:"table:user_api_keys"`

	ID         string      `bun:"id,pk"`
	KeyHash    string      `bun:"key_hash"`
	UserID     string      `bun:"user_id"`
	Name       string      `bun:"name,default:''"`
	Scope      APIKeyScope `bun:"scope"`
	LastUsedAt *time.Time  `bun:"last_used_at"`
	CreatedAt  time.Time   `bun:"created_at"`
	UpdatedAt  time.Time   `bun:"updated_at"`

	// APIKey is the key in plain, set only on the value that created it,
	// which is the one time it is shown.
	APIKey string `bun:"-"`

	User *User `bun:"rel:belongs-to,join:user_id=id"`
}

// HashAPIKey is what user_api_keys stores of a key: its SHA-256 in hex. A key
// is random, so it needs no slow hash or salt. Migration
// user_api_keys_hashed holds a frozen copy for the keys that existed then.
func HashAPIKey(key string) string {
	sum := sha256.Sum256([]byte(key))

	return hex.EncodeToString(sum[:])
}

// BeforeAppendModel stamps the row's timestamps on insert and update.
func (m *UserAPIKey) BeforeAppendModel(_ context.Context, query bun.Query) error {
	if m != nil {
		stampTimes(query, &m.CreatedAt, &m.UpdatedAt)
	}

	return nil
}

// UserNotice is a row of user_notices: a one-time notice the user dismissed.
type UserNotice struct {
	bun.BaseModel `bun:"table:user_notices"`

	UserID      string    `bun:"user_id,pk"`
	Notice      string    `bun:"notice,pk"`
	DismissedAt time.Time `bun:"dismissed_at"`
}

// UserProfile is a row of user_profiles.
type UserProfile struct {
	bun.BaseModel `bun:"table:user_profiles"`

	UserID    string    `bun:"user_id,pk"`
	About     string    `bun:"about"`
	UpdatedAt time.Time `bun:"updated_at"`

	User *User `bun:"rel:belongs-to,join:user_id=id"`
}

// BeforeAppendModel stamps the row's timestamps on insert and update.
func (m *UserProfile) BeforeAppendModel(_ context.Context, query bun.Query) error {
	if m != nil {
		stampTimes(query, nil, &m.UpdatedAt)
	}

	return nil
}

// UserStyle is a row of user_styles.
type UserStyle struct {
	bun.BaseModel `bun:"table:user_styles"`

	ID        string     `bun:"id,pk"`
	UserID    string     `bun:"user_id"`
	Styles    string     `bun:"styles"`
	CreatedAt *time.Time `bun:"created_at"`
	UpdatedAt *time.Time `bun:"updated_at"`

	User *User `bun:"rel:belongs-to,join:user_id=id"`
}

// BeforeAppendModel stamps the row's timestamps on insert and update.
func (m *UserStyle) BeforeAppendModel(_ context.Context, query bun.Query) error {
	if m != nil {
		stampTimes(query, &m.CreatedAt, &m.UpdatedAt)
	}

	return nil
}

// UserColumns names the users columns a caller may list in a partial save
// (repo.SaveUser).
var UserColumns = struct {
	Timezone, ProfileVisibility, EmailSubscriptionsEnabled, AvatarUploadID, UpdatedAt string
}{
	Timezone:                  "timezone",
	ProfileVisibility:         "profile_visibility",
	EmailSubscriptionsEnabled: "email_subscriptions_enabled",
	AvatarUploadID:            "avatar_upload_id",
	UpdatedAt:                 "updated_at",
}

// LoginAttemptColumns names the login_attempts columns a caller may list in
// a partial save (repo.SaveLoginAttempt).
var LoginAttemptColumns = struct {
	UsedAt, WrongTries, CodeHash, ExpiresAt string
}{
	UsedAt:     "used_at",
	WrongTries: "wrong_tries",
	CodeHash:   "code_hash",
	ExpiresAt:  "expires_at",
}
