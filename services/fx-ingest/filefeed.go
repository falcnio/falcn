package fxingest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// DefaultMaxLineBytes caps one JSON-lines record. A longer line is a
// rejected line (counted), never a silently truncated read.
const DefaultMaxLineBytes = 1 << 20

// LineStats is counts-only accounting for one JSON-lines parse.
type LineStats struct {
	TotalLines int
	BlankLines int
	Accepted   int
	Rejected   int // malformed/invalid/oversized lines, each skipped
}

// ParseJSONLines parses a JSON-lines tick stream.
//
// Failure policy (chosen and documented here): per-line fail-closed.
// A malformed line — bad JSON, unknown field, number instead of a digit
// string, unknown/USD currency, non-canonical rate, bad timestamp, bad
// source slug, oversized line — is counted in Rejected and skipped;
// every valid line before and after it is still accepted. Rationale:
// this feed is the recorded/replay path (sealed recordings and
// server-side replays), where a corrupt or truncated tail must not
// discard hours of valid ticks, and a bad line can never be written
// because it never becomes a Tick. An I/O read error, by contrast,
// fails the whole fetch: partial reads are not silently trusted. The
// HTTP feed deliberately differs (whole-snapshot rejection, see
// ParseTickArray): a snapshot is one upstream statement of contract,
// a replay log is a long append-only record.
func ParseJSONLines(r io.Reader, maxLineBytes int) ([]Tick, LineStats, error) {
	if maxLineBytes <= 0 {
		return nil, LineStats{}, fmt.Errorf("%w: max line bytes %d invalid", ErrFeedConfig, maxLineBytes)
	}
	br := bufio.NewReader(r)
	var stats LineStats
	var ticks []Tick
	for {
		line, present, oversized, eof, err := readLineLimited(br, maxLineBytes)
		if err != nil {
			return nil, stats, fmt.Errorf("%w: %v", ErrFeedFetch, err)
		}
		if present {
			stats.TotalLines++
			trimmed := strings.TrimSpace(string(line))
			switch {
			case oversized:
				stats.Rejected++
			case trimmed == "":
				stats.BlankLines++
			default:
				tick, perr := decodeTickObject([]byte(trimmed))
				if perr != nil {
					stats.Rejected++
				} else {
					stats.Accepted++
					ticks = append(ticks, tick)
				}
			}
		}
		if eof {
			break
		}
	}
	return ticks, stats, nil
}

// readLineLimited reads one \n-terminated line, retaining at most
// limit+1 of its bytes. It reports whether a line was present at all
// (a bare "\n" is a present blank line; clean EOF is not), whether the
// line exceeded limit bytes (oversized lines are fully consumed so
// parsing resumes at the next line, without buffering them whole),
// and whether the stream ended on this line.
func readLineLimited(br *bufio.Reader, limit int) (line []byte, present, oversized, eof bool, err error) {
	var buf []byte
	total := 0
	for {
		chunk, rerr := br.ReadSlice('\n')
		total += len(chunk)
		if len(buf) <= limit {
			keep := limit + 1 - len(buf)
			if keep > len(chunk) {
				keep = len(chunk)
			}
			buf = append(buf, chunk[:keep]...)
		}
		content := total
		if rerr == nil {
			content-- // exclude the newline itself
		}
		if content > limit {
			oversized = true
		}
		switch {
		case errors.Is(rerr, bufio.ErrBufferFull):
			continue // chunk is a full buffer; keep consuming this line
		case errors.Is(rerr, io.EOF):
			return trimLineEnding(buf), total > 0, oversized, true, nil
		case rerr != nil:
			return nil, false, false, false, rerr
		default:
			return trimLineEnding(buf), true, oversized, false, nil
		}
	}
}

func trimLineEnding(b []byte) []byte {
	b = trimSuffixByte(b, '\n')
	b = trimSuffixByte(b, '\r')
	return b
}

func trimSuffixByte(b []byte, c byte) []byte {
	if len(b) > 0 && b[len(b)-1] == c {
		return b[:len(b)-1]
	}
	return b
}

// FileFeedSource is the recorded/replay FeedSource: it re-reads a
// JSON-lines file on every Fetch (one tick object per line). Path comes
// from -file / FX_FEED_FILE — never from tick data. In -loop mode this
// re-reads the whole recording each cycle; writes are idempotent
// (ON CONFLICT DO NOTHING), so replays are safe but -once is the
// intended mode for a sealed recording. LastStats exposes the most
// recent parse accounting for the runner's counts-only logs.
type FileFeedSource struct {
	Path         string
	MaxLineBytes int // 0 = DefaultMaxLineBytes

	mu        sync.Mutex
	lastStats LineStats
}

// NewFileFeedSource builds a file feed with the default line cap.
func NewFileFeedSource(path string) (*FileFeedSource, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: fx feed file path empty", ErrFeedConfig)
	}
	return &FileFeedSource{Path: path, MaxLineBytes: DefaultMaxLineBytes}, nil
}

func (s *FileFeedSource) Fetch(ctx context.Context) ([]Tick, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	maxLine := s.MaxLineBytes
	if maxLine == 0 {
		maxLine = DefaultMaxLineBytes
	}
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot open feed file", ErrFeedFetch)
	}
	defer f.Close()
	ticks, stats, err := ParseJSONLines(f, maxLine)
	s.mu.Lock()
	s.lastStats = stats
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ticks, nil
}

// LastStats returns the parse accounting of the most recent Fetch
// (zero before the first).
func (s *FileFeedSource) LastStats() LineStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastStats
}
