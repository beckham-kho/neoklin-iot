package device

import "time"

type Status struct {
	Online     bool   `json:"online"`
	State      string `json:"state"`
	Course     int    `json:"course"`
	Remain     int    `json:"remain"`
	Error      string `json:"error"`
	Reservable bool   `json:"reservable"`
	Payable    bool   `json:"payable"`
	Speed      int    `json:"speed"`
	Code       string `json:"code"`
	TS         int64  `json:"ts"`
}

type Event struct {
	Event  string `json:"event"`
	Type   string `json:"type"`
	Detail string `json:"detail"`
	TS     int64  `json:"ts"`
}

type Machine struct {
	ID         int64      `json:"-"`
	DeviceID   string     `json:"deviceId"`
	Outlet     string     `json:"outlet"`
	Machine    string     `json:"machine"`
	Name       string     `json:"name"`
	Online     bool       `json:"online"`
	State      string     `json:"state"`
	Course     int        `json:"course"`
	Remain     int        `json:"remain"`
	Error      string     `json:"error"`
	Code       string     `json:"code"`
	Speed      int        `json:"speed"`
	Reservable bool       `json:"reservable"`
	Payable    bool       `json:"payable"`
	LastSeen   *time.Time `json:"lastSeen"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

type EventRecord struct {
	ID         int64     `json:"id"`
	Event      string    `json:"event"`
	Type       string    `json:"type"`
	Detail     string    `json:"detail"`
	DeviceTS   int64     `json:"deviceTs"`
	ReceivedAt time.Time `json:"receivedAt"`
}
