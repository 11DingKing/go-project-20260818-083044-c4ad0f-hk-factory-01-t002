package storage

import "time"

func nowUnix() int64 {
	return time.Now().Unix()
}

// Clock is the minimal clock interface needed by storage.
type Clock interface {
	Now() time.Time
	UnixNow() int64
}
