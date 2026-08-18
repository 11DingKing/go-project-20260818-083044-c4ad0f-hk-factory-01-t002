package logging

import (
	"os"
	"time"

	"github.com/rs/zerolog"
)

// Logger wraps zerolog.Logger to provide a stable interface across the codebase.
type Logger struct {
	zl zerolog.Logger
}

func New(level, format string) *Logger {
	var zl zerolog.Logger
	switch format {
	case "console":
		zl = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339}).
			With().Timestamp().Caller().Logger()
	default:
		zl = zerolog.New(os.Stderr).With().Timestamp().Logger()
	}
	switch level {
	case "debug":
		zl = zl.Level(zerolog.DebugLevel)
	case "info":
		zl = zl.Level(zerolog.InfoLevel)
	case "warn":
		zl = zl.Level(zerolog.WarnLevel)
	case "error":
		zl = zl.Level(zerolog.ErrorLevel)
	default:
		zl = zl.Level(zerolog.InfoLevel)
	}
	return &Logger{zl: zl}
}

func (l *Logger) Info() *Entry  { return &Entry{e: l.zl.Info()} }
func (l *Logger) Warn() *Entry  { return &Entry{e: l.zl.Warn()} }
func (l *Logger) Error() *Entry { return &Entry{e: l.zl.Error()} }
func (l *Logger) Debug() *Entry { return &Entry{e: l.zl.Debug()} }
func (l *Logger) Fatal() *Entry { return &Entry{e: l.zl.Fatal()} }

func (l *Logger) With() Context { return Context{c: l.zl.With()} }

type Context struct{ c zerolog.Context }

func (c Context) Str(key, val string) Context     { c.c = c.c.Str(key, val); return c }
func (c Context) Int(key string, v int) Context   { c.c = c.c.Int(key, v); return c }
func (c Context) Bool(key string, v bool) Context { c.c = c.c.Bool(key, v); return c }
func (c Context) Logger() *Logger                 { return &Logger{zl: c.c.Logger()} }

type Entry struct{ e *zerolog.Event }

func (e *Entry) Str(key, val string) *Entry             { e.e = e.e.Str(key, val); return e }
func (e *Entry) Int(key string, v int) *Entry           { e.e = e.e.Int(key, v); return e }
func (e *Entry) Int64(key string, v int64) *Entry       { e.e = e.e.Int64(key, v); return e }
func (e *Entry) Interface(key string, v any) *Entry     { e.e = e.e.Interface(key, v); return e }
func (e *Entry) Err(err error) *Entry                   { e.e = e.e.Err(err); return e }
func (e *Entry) Dur(key string, v time.Duration) *Entry { e.e = e.e.Dur(key, v); return e }
func (e *Entry) Time(key string, v time.Time) *Entry    { e.e = e.e.Time(key, v); return e }
func (e *Entry) Msg(msg string)                         { e.e.Msg(msg) }
func (e *Entry) Msgf(format string, args ...any)        { e.e.Msgf(format, args...) }
