package notion

import (
	"net/http"

	"github.com/bba70/blogs/internal/pkg/response"
)

func ResultsHandler(s *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		results, err := s.results(r.Context())
		if err != nil {
			response.Error(w, http.StatusInternalServerError, response.CodeInternal, "无法读取同步记录")
			return
		}
		response.JSON(w, http.StatusOK, results)
	}
}
