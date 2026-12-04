package command

import (
	"encoding/json"
	"time"
)

const (
	StatusPending     = "pending"
	StatusSending     = "sending"
	StatusSent        = "sent"
	StatusConfirmed   = "confirmed"
	StatusRejected    = "rejected"
	StatusUnconfirmed = "unconfirmed"
	StatusExpired     = "expired"
	StatusFailed      = "failed"
)

type Command struct {
	ID         int64           `json:"id"`
	DeviceID   string          `json:"deviceId"`
	Cmd        string          `json:"cmd"`
	Status     string          `json:"status"`
	Ref        *string         `json:"ref"`
	Attempts   int             `json:"attempts"`
	LastError  string          `json:"lastError"`
	Payload    json.RawMessage `json:"payload"`
	CreatedAt  time.Time       `json:"createdAt"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	SentAt     *time.Time      `json:"sentAt"`
	ResolvedAt *time.Time      `json:"resolvedAt"`
}

type Request struct {
	Cmd     string `json:"-"`
	Course  int    `json:"course"`
	Paid    int    `json:"paid"`
	Ref     string `json:"ref"`
	Code    string `json:"code"`
	Seconds int    `json:"seconds"`
	Factor  int    `json:"factor"`
	Action  string `json:"action"`
}

type Claimed struct {
	ID       int64
	Outlet   string
	Machine  string
	Payload  []byte
	Attempts int
}

type Kind int

const (
	KindInvalid Kind = iota + 1
	KindNotFound
	KindConflict
)

type Error struct {
	Kind Kind
	Msg  string
}

func (e *Error) Error() string {
	return e.Msg
}
