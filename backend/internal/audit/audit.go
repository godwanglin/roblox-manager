// Package audit appends one JSON line per write action (edit, delete, restore, ban,
// message, restart) to data/audit.log, including the value before the change so a
// mistake can always be undone by hand.
package audit

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Event struct {
	Time     time.Time       `json:"time"`
	Action   string          `json:"action"`
	Universe string          `json:"universe,omitempty"`
	Target   string          `json:"target,omitempty"`
	Detail   any             `json:"detail,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Remote   string          `json:"remote,omitempty"`
}

type Log struct {
	mu   sync.Mutex
	path string
}

func New(dir string) (*Log, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Log{path: filepath.Join(dir, "audit.log")}, nil
}

func (l *Log) Write(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// Recent returns up to n newest events (newest first).
func (l *Log) Recent(n int) ([]json.RawMessage, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.Open(l.path)
	if os.IsNotExist(err) {
		return []json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var all []json.RawMessage
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		all = append(all, line)
		if len(all) > n*4 && len(all) > 4000 {
			all = all[len(all)-n:]
		}
	}
	if len(all) > n {
		all = all[len(all)-n:]
	}
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all, sc.Err()
}
