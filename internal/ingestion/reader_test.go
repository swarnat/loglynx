// MIT License
//
// # Copyright (c) 2026 Kolin
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.
package ingestion

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	parsers "loglynx/internal/parser"

	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testLogger() *pterm.Logger {
	return pterm.DefaultLogger.WithLevel(pterm.LogLevelDisabled)
}

func writeLog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "access.log")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func appendLog(t *testing.T, path, content string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString(content)
	require.NoError(t, err)
	require.NoError(t, file.Close())
}

// readOnce reads one batch and confirms the position like the processor does
func readOnce(t *testing.T, reader *IncrementalReader, maxLines int) ([]string, int64) {
	t.Helper()
	lines, position, inode, lastLine, err := reader.ReadBatch(maxLines)
	require.NoError(t, err)
	reader.UpdatePosition(position, inode, lastLine)
	return lines, position
}

// numberedLines returns count lines and the same lines as file content
func numberedLines(count int) ([]string, string) {
	lines := make([]string, count)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%05d", i)
	}
	return lines, strings.Join(lines, "\n") + "\n"
}

func TestReadBatch_AppendedLinesOneByOne(t *testing.T) {
	path := writeLog(t, "first\n")
	reader := NewIncrementalReader(path, 0, 0, "", testLogger())

	lines, _ := readOnce(t, reader, 10)
	assert.Equal(t, []string{"first"}, lines)

	for i := range 5 {
		line := fmt.Sprintf("appended-%d", i)
		appendLog(t, path, line+"\n")
		lines, _ = readOnce(t, reader, 10)
		assert.Equal(t, []string{line}, lines)
	}

	lines, _ = readOnce(t, reader, 10)
	assert.Empty(t, lines)
}

func TestReadBatch_BlockLargerThanLimit(t *testing.T) {
	expected, content := numberedLines(2500)

	for _, limit := range []int{1, 7, 1000} {
		t.Run(fmt.Sprintf("limit %d", limit), func(t *testing.T) {
			reader := NewIncrementalReader(writeLog(t, content), 0, 0, "", testLogger())

			var got []string
			for {
				lines, position := readOnce(t, reader, limit)
				if len(lines) == 0 {
					break
				}
				got = append(got, lines...)
				assert.LessOrEqual(t, len(lines), limit)
				assert.Equal(t, int64(len(got)*len("line-00000\n")), position)
			}
			assert.Equal(t, expected, got)
		})
	}
}

func TestReadBatch_IncompleteLastLine(t *testing.T) {
	path := writeLog(t, "first\nsec")
	reader := NewIncrementalReader(path, 0, 0, "", testLogger())

	lines, position := readOnce(t, reader, 10)
	assert.Equal(t, []string{"first"}, lines)
	assert.Equal(t, int64(len("first\n")), position)

	appendLog(t, path, "ond")
	lines, _ = readOnce(t, reader, 10)
	assert.Empty(t, lines)

	appendLog(t, path, "\nthird\n")
	lines, _ = readOnce(t, reader, 10)
	assert.Equal(t, []string{"second", "third"}, lines)
}

func TestReadBatch_EmptyLinesAdvancePosition(t *testing.T) {
	path := writeLog(t, "first\n")
	reader := NewIncrementalReader(path, 0, 0, "", testLogger())
	readOnce(t, reader, 10)

	appendLog(t, path, "\n\r\n\n")
	lines, position := readOnce(t, reader, 1)
	assert.Empty(t, lines)
	assert.Equal(t, int64(len("first\n\n\r\n\n")), position)

	// Writers that put an empty line in front of every block must not lose or repeat lines
	appendLog(t, path, "\nsecond\n")
	lines, _ = readOnce(t, reader, 10)
	assert.Equal(t, []string{"second"}, lines)
}

func TestReadBatch_CRLF(t *testing.T) {
	reader := NewIncrementalReader(writeLog(t, "first\r\nsecond\r\n"), 0, 0, "", testLogger())

	lines, position := readOnce(t, reader, 1)
	assert.Equal(t, []string{"first"}, lines)
	assert.Equal(t, int64(len("first\r\n")), position)

	lines, _ = readOnce(t, reader, 1)
	assert.Equal(t, []string{"second"}, lines)
}

func TestReadBatch_OversizedLineIsSkipped(t *testing.T) {
	content := "first\n" + strings.Repeat("x", maxLineSize+1) + "\nlast\n"
	reader := NewIncrementalReader(writeLog(t, content), 0, 0, "", testLogger())

	lines, position := readOnce(t, reader, 10)
	assert.Equal(t, []string{"first", "last"}, lines)
	assert.Equal(t, int64(len(content)), position)
}

func TestReadBatch_StoredPosition(t *testing.T) {
	long := strings.Repeat("y", 10000) // longer than one look-back block
	content := "first\n" + long + "\nlast\n"

	tests := []struct {
		name     string
		position int
		expected []string
	}{
		{"line start", len("first\n"), []string{long, "last"}},
		{"inside first line", 3, []string{"first", long, "last"}},
		{"inside long line", len("first\n") + 9000, []string{long, "last"}},
		{"on the newline", len("first"), []string{"first", long, "last"}},
		{"end of file", len(content), []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewIncrementalReader(writeLog(t, content), int64(tt.position), 0, "", testLogger())
			lines, position := readOnce(t, reader, 10)
			assert.Equal(t, tt.expected, lines)
			assert.Equal(t, int64(len(content)), position)
		})
	}
}

func TestReadBatch_Rotation(t *testing.T) {
	t.Run("truncated", func(t *testing.T) {
		path := writeLog(t, "old-1\nold-2\n")
		reader := NewIncrementalReader(path, 0, 0, "", testLogger())
		readOnce(t, reader, 10)

		require.NoError(t, os.WriteFile(path, []byte("new-1\n"), 0o600))
		lines, _ := readOnce(t, reader, 10)
		assert.Equal(t, []string{"new-1"}, lines)
	})

	t.Run("replaced by a larger file", func(t *testing.T) {
		path := writeLog(t, "old-1\n")
		reader := NewIncrementalReader(path, 0, 0, "", testLogger())
		readOnce(t, reader, 10)

		require.NoError(t, os.Rename(path, path+".1"))
		require.NoError(t, os.WriteFile(path, []byte("new-1\nnew-2\nnew-3\n"), 0o600))
		lines, _ := readOnce(t, reader, 10)
		assert.Equal(t, []string{"new-1", "new-2", "new-3"}, lines)

		appendLog(t, path, "new-4\n")
		lines, _ = readOnce(t, reader, 10)
		assert.Equal(t, []string{"new-4"}, lines)
	})
}

func caddyParser(t *testing.T) parsers.LogParser {
	t.Helper()
	parser, err := parsers.NewRegistry(testLogger()).Get("caddy")
	require.NoError(t, err)
	return parser
}

func caddyLine(timestamp time.Time, uri string) string {
	return fmt.Sprintf(`{"level":"info","ts":%d.5,"logger":"http.log.access.log0","msg":"handled request",`+
		`"request":{"remote_ip":"192.0.2.1","client_ip":"192.0.2.1","proto":"HTTP/2.0","method":"GET",`+
		`"host":"example.org","uri":"%s","headers":{}},"bytes_read":0,"duration":0.001,"size":10,"status":200,`+
		`"resp_headers":{}}`, timestamp.Unix(), uri)
}

func TestFindStartPositionByDate_KeepsAllRecentLines(t *testing.T) {
	now := time.Now()
	cutoff := now.AddDate(0, 0, -10)

	for _, separator := range []string{"\n", "\n\n"} {
		for _, oldLines := range []int{0, 1, 37} {
			t.Run(fmt.Sprintf("separator %q, %d old lines", separator, oldLines), func(t *testing.T) {
				var content strings.Builder
				for i := range oldLines {
					content.WriteString(caddyLine(cutoff.Add(-time.Hour), fmt.Sprintf("/old-%d", i)) + separator)
				}
				for i := range 100 {
					content.WriteString(caddyLine(now.Add(-time.Hour), fmt.Sprintf("/new-%d", i)) + separator)
				}

				reader := NewIncrementalReader(writeLog(t, content.String()), 0, 0, "", testLogger())
				start, err := reader.FindStartPositionByDate(cutoff, caddyParser(t))
				require.NoError(t, err)
				reader.UpdatePosition(start, 0, "")

				lines, _ := readOnce(t, reader, 1000)
				recent := 0
				for _, line := range lines {
					if strings.Contains(line, `"/new-`) {
						recent++
					}
				}
				assert.Equal(t, 100, recent)
				// The search may stop inside the last old line, which is then read as a whole
				assert.LessOrEqual(t, len(lines)-recent, 1)
			})
		}
	}
}
