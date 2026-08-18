package pagination

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
)

// Cursor is an opaque pagination token. It encodes (lastKey, offset) pair.
type Cursor struct {
	LastKey string `json:"lk"`
	Offset  int    `json:"off"`
}

// Encode serialises a cursor to a base64 string.
func Encode(c Cursor) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.URLEncoding.EncodeToString(data), nil
}

// Decode deserialises a cursor from a base64 string.
func Decode(s string) (Cursor, error) {
	if s == "" {
		return Cursor{}, nil
	}
	data, err := base64.URLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, fmt.Errorf("decode cursor: %w", err)
	}
	var c Cursor
	if err := json.Unmarshal(data, &c); err != nil {
		return Cursor{}, fmt.Errorf("unmarshal cursor: %w", err)
	}
	return c, nil
}

// Page holds paginated results.
type Page[T any] struct {
	Items      []T    `json:"items"`
	Total      int    `json:"total"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

// Params holds pagination request parameters.
type Params struct {
	PageSize int
	Cursor   string
}

// DefaultPageSize is the default page size when none is specified.
const DefaultPageSize = 20

// MaxPageSize is the maximum allowed page size.
const MaxPageSize = 200

// Normalize clamps page size and decodes the cursor.
func Normalize(pageSize int, cursor string) (Params, Cursor, error) {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	if pageSize > MaxPageSize {
		pageSize = MaxPageSize
	}
	c, err := Decode(cursor)
	if err != nil {
		return Params{}, Cursor{}, fmt.Errorf("invalid cursor: %w", err)
	}
	return Params{PageSize: pageSize, Cursor: cursor}, c, nil
}

// OffsetFromCursor extracts the offset from a cursor string (convenience).
func OffsetFromCursor(cursor string, pageSize int) (int, error) {
	c, err := Decode(cursor)
	if err != nil {
		return 0, err
	}
	offset := c.Offset
	if offset < 0 {
		offset = 0
	}
	return offset, nil
}

// EncodeOffset builds a cursor from a simple offset.
func EncodeOffset(offset int) string {
	c, _ := Encode(Cursor{Offset: offset})
	return c
}

// IntToCursor is a helper for integer-based cursors.
func IntToCursor(n int) string {
	return EncodeOffset(n)
}

// CursorToInt reverses IntToCursor.
func CursorToInt(s string) (int, error) {
	c, err := Decode(s)
	if err != nil {
		return 0, err
	}
	return c.Offset, nil
}

// String helpers ------------------------------------------------

func (c Cursor) String() string {
	return "offset=" + strconv.Itoa(c.Offset) + ",lastKey=" + c.LastKey
}
