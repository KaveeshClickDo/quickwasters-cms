package fake

import (
	"context"
	"sync"

	"quickwasters-cms/repository"
)

// Enquiries is an in-memory repository.Enquiries. Err, when set, fails every
// call.
type Enquiries struct {
	mu    sync.Mutex
	Saved []repository.EnquiryInput
	Err   error
}

var _ repository.Enquiries = (*Enquiries)(nil)

func (e *Enquiries) CreateEnquiry(_ context.Context, in repository.EnquiryInput) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Err != nil {
		return 0, e.Err
	}
	e.Saved = append(e.Saved, in)
	return int64(1000 + len(e.Saved)), nil
}
