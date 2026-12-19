// Package xlog es un logger simple por líneas con rotación por tamaño,
// compartido por GUI, CLI y procesos hijos (warp, tor, router).
package xlog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// MaxBytes es el tamaño máximo de un log antes de rotar a .old.
const MaxBytes = 2 * 1024 * 1024

type Logger struct {
	mu   sync.Mutex
	path string
	f    *os.File
	echo bool // también escribir a stdout (CLI)
}

// New crea un logger para la ruta dada. echo=true imprime además en stdout.
func New(path string, echo bool) *Logger { return &Logger{path: path, echo: echo} }

// Logf escribe una línea con marca de tiempo ISO-8601 UTC.
func (l *Logger) Logf(format string, args ...any) {
	line := time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + " " + fmt.Sprintf(format, args...)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.echo {
		fmt.Fprintln(os.Stdout, line)
	}
	if l.ensure() != nil {
		return
	}
	fmt.Fprintln(l.f, line)
	st, err := l.f.Stat()
	if err == nil && st.Size() > MaxBytes {
		l.rotateLocked()
	}
}

func (l *Logger) ensure() error {
	if l.f != nil {
		return nil
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o755)
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	l.f = f
	return err
}

func (l *Logger) rotateLocked() {
	l.f.Close()
	l.f = nil
	_ = os.Rename(l.path, l.path+".old")
}

// Close cierra el archivo si estaba abierto.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

// Tail devuelve las últimas n líneas del archivo de log (sin ANSI).
func (l *Logger) Tail(n int) []string {
	raw, err := os.ReadFile(l.path)
	if err != nil || len(raw) == 0 {
		if _, err := os.Stat(l.path + ".old"); err == nil {
			raw2, _ := os.ReadFile(l.path + ".old")
			raw = append(raw2, raw...)
		}
	}
	lines := splitLines(string(raw))
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Discard es un logger que no escribe nada (tests).
func Discard() *Logger { return &Logger{path: os.DevNull} }

var _ io.Writer = (*devNullWriter)(nil)

type devNullWriter struct{}

func (devNullWriter) Write(p []byte) (int, error) { return len(p), nil }
