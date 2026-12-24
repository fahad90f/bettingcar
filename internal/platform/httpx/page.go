package httpx

import (
	"fmt"
	"math"
	"net/http"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// Page is a validated request for one page of a collection.
type Page struct {
	Number int // 1-based
	Size   int
}

// Limit is the LIMIT for the page's query.
func (p Page) Limit() int32 { return int32(p.Size) }

// Offset is the OFFSET for the page's query.
func (p Page) Offset() int32 { return int32((p.Number - 1) * p.Size) }

// PageInfo is the "page" member of a paginated response.
type PageInfo struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"page_size"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"total_pages"`
}

// Info describes the page within a collection of total items.
func (p Page) Info(total int64) PageInfo {
	info := PageInfo{Page: p.Number, PageSize: p.Size, Total: max(total, 0)}
	if p.Size > 0 {
		info.TotalPages = (info.Total + int64(p.Size) - 1) / int64(p.Size)
	}
	return info
}

// ParsePage reads the page and page_size query parameters. page defaults to 1 and
// page_size to defaultSize. A page below 1, a size outside 1..maxSize or a page so
// far out that its offset would overflow is a validation error rather than being
// silently adjusted, as the contract declares these bounds.
func ParsePage(r *http.Request, defaultSize, maxSize int) (Page, error) {
	page := Page{Number: 1, Size: defaultSize}
	var problems []apperr.FieldError

	if number, present, err := QueryInt[int](r, "page"); err != nil || (present && number < 1) {
		problems = append(problems, apperr.Field("page", "out_of_range", "Must be 1 or more."))
	} else if present {
		page.Number = number
	}
	if size, present, err := QueryInt[int](r, "page_size"); err != nil || (present && (size < 1 || size > maxSize)) {
		problems = append(problems, apperr.Field("page_size", "out_of_range", fmt.Sprintf("Must be between 1 and %d.", maxSize)))
	} else if present {
		page.Size = size
	}
	// Compared by division: the product could overflow before it is checked.
	if len(problems) == 0 && int64(page.Number-1) > math.MaxInt32/int64(max(page.Size, 1)) {
		problems = append(problems, apperr.Field("page", "out_of_range", "Is beyond the end of any collection."))
	}
	if len(problems) > 0 {
		return Page{}, apperr.Validation(problems...)
	}
	return page, nil
}
