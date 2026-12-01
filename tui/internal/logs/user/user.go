package user

import "github.com/tom-draper/nginx-analytics/tui/internal/logs/nginx"

// ID identifies a user by IP address and user agent. It is a comparable
// struct rather than a joined string so map lookups don't allocate.
type ID struct {
	IPAddress string
	UserAgent string
}

func UserID(log nginx.NGINXLog) ID {
	return ID{IPAddress: log.IPAddress, UserAgent: log.UserAgent}
}
