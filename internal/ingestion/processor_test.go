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
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"loglynx/internal/database/models"
	"loglynx/internal/database/repositories"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// startProcessor runs a processor on path that continues at position, with a real database
func startProcessor(t *testing.T, path string, position int64, batchSize int) (*gorm.DB, *SourceProcessor) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db") + "?_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.LogSource{}, &models.HTTPRequest{}))

	source := &models.LogSource{Name: "test", Path: path, ParserType: "caddy", LastPosition: position}
	require.NoError(t, db.Create(source).Error)

	logger := testLogger()
	processor := NewSourceProcessor(source, caddyParser(t), repositories.NewHTTPRequestRepository(db, logger),
		repositories.NewLogSourceRepository(db), nil, nil, logger, batchSize, 2, true)
	return db, processor
}

func countRequests(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&models.HTTPRequest{}).Count(&count).Error)
	return count
}

func TestSourceProcessor_CountsEveryLineOnce(t *testing.T) {
	now := time.Now()
	path := writeLog(t, caddyLine(now, "/start")+"\n")
	db, processor := startProcessor(t, path, 0, 10)
	processor.Start()

	// Blocks below and above the batch size, with and without a leading empty line
	expected := int64(1)
	for block, size := range []int{1, 1, 25, 1, 40} {
		content := ""
		if block%2 == 1 {
			content = "\n"
		}
		for i := range size {
			content += caddyLine(now, fmt.Sprintf("/block-%d-%d", block, i)) + "\n"
		}
		appendLog(t, path, content)
		expected += int64(size)
		assert.Eventually(t, func() bool { return countRequests(t, db) == expected }, 5*time.Second, 20*time.Millisecond)
	}
	processor.Stop()
	assert.Equal(t, expected, countRequests(t, db))
}

func TestSourceProcessor_ContinuesAtPositionInsideImportedLine(t *testing.T) {
	now := time.Now()
	imported := caddyLine(now, "/imported")
	path := writeLog(t, imported+"\n"+caddyLine(now, "/next")+"\n")

	// Older versions also consumed a last line without a newline
	db, processor := startProcessor(t, path, int64(len(imported)), 10)
	event, err := processor.parser.Parse(imported)
	require.NoError(t, err)
	require.NoError(t, db.Create(processor.convertToDBModel(event)).Error)

	processor.Start()
	assert.Eventually(t, func() bool { return countRequests(t, db) == 2 }, 5*time.Second, 20*time.Millisecond)
	processor.Stop()
	assert.Equal(t, int64(2), countRequests(t, db))
}

// flushTracker records how many requests were stored when a position was saved
type flushTracker struct {
	mu     sync.Mutex
	path   string
	stored int
	early  []int64
}

type trackedRequestRepo struct {
	repositories.HTTPRequestRepository
	*flushTracker
}

func (f trackedRequestRepo) CreateBatch(requests []*models.HTTPRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored += len(requests)
	return nil
}

type trackedSourceRepo struct {
	repositories.LogSourceRepository
	*flushTracker
}

func (f trackedSourceRepo) UpdateTracking(_ string, position int64, _ int64, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	content, err := os.ReadFile(f.path)
	if err != nil {
		return err
	}
	if bytes.Count(content[:position], []byte("\n")) > f.stored {
		f.early = append(f.early, position)
	}
	return nil
}

func TestSourceProcessor_SavesPositionOnlyAfterFlush(t *testing.T) {
	now := time.Now()
	path := writeLog(t, caddyLine(now, "/start")+"\n")
	tracker := &flushTracker{path: path}
	source := &models.LogSource{Name: "test", Path: path}
	processor := NewSourceProcessor(source, caddyParser(t), trackedRequestRepo{flushTracker: tracker},
		trackedSourceRepo{flushTracker: tracker}, nil, nil, testLogger(), 1000, 1, true)
	processor.Start()

	const appended = 30
	for i := range appended {
		appendLog(t, path, caddyLine(now, fmt.Sprintf("/%d", i))+"\n")
		time.Sleep(50 * time.Millisecond)
	}
	processor.Stop()

	assert.Equal(t, appended+1, tracker.stored)
	assert.Empty(t, tracker.early, "position saved while requests were still pending")
}
