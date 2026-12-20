package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"loglynx/internal/database/repositories"

	"github.com/gin-gonic/gin"
	"github.com/pterm/pterm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestGetPathTimeline(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockRepo := new(MockStatsRepository)
	logger := pterm.DefaultLogger
	handler := NewDashboardHandler(mockRepo, nil, &logger)

	call := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest("GET", "/api/v1/stats/timeline/path?"+query, nil)
		handler.GetPathTimeline(c)
		return w
	}

	t.Run("forwards path, match and hours", func(t *testing.T) {
		mockRepo.On("GetPathTimeline", "/api/users", "prefix", 48, mock.Anything, mock.Anything).
			Return([]*repositories.TimelineData{}, nil).Once()

		w := call("path=/api/users&match=prefix&hours=48")

		assert.Equal(t, http.StatusOK, w.Code)
		mockRepo.AssertExpectations(t)
	})

	t.Run("defaults to exact match", func(t *testing.T) {
		mockRepo.On("GetPathTimeline", "/", "exact", 168, mock.Anything, mock.Anything).
			Return([]*repositories.TimelineData{}, nil).Once()

		assert.Equal(t, http.StatusOK, call("path=/").Code)
		mockRepo.AssertExpectations(t)
	})

	t.Run("rejects missing path", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, call("hours=24").Code)
	})

	t.Run("rejects unknown match mode", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, call("path=/x&match=regex").Code)
	})
}
