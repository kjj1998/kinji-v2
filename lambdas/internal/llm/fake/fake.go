// Package fake provides an llm.Extractor for tests: it returns a canned result and records
// what it was asked, so handler logic can be tested without calling a provider.
package fake

import (
	"context"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

// Extractor returns Result and Err from every Extract call, and records each Input.
// Not safe for concurrent use: add a mutex if the handler ever extracts in goroutines.
type Extractor struct {
	// Result is what every call returns.
	Result llm.Extraction

	// Err is returned alongside Result. Set it to test the handler's failure path.
	Err error

	// Inputs is every Input passed in, in call order, so a test can check what the
	// handler sent: the payload, the categories, the received time.
	Inputs []llm.Input
}

var _ llm.Extractor = (*Extractor)(nil)

// Extract records in and returns the canned Result and Err.
func (f *Extractor) Extract(ctx context.Context, in llm.Input) (llm.Extraction, error) {
	f.Inputs = append(f.Inputs, in)

	return f.Result, f.Err
}
