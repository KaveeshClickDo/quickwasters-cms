package fake

import (
	"context"
	"sync"

	"quickwasters-cms/repository"
)

// Enquiries is an in-memory repository.Enquiries. Err, when set, fails every
// call.
type Enquiries struct {
	mu     sync.Mutex
	Saved  []repository.EnquiryInput
	Emails []repository.EnquiryEmailIn // the emails kept for the enquiries' history
	Err    error
}

func (e *Enquiries) LogEnquiryEmail(_ context.Context, in repository.EnquiryEmailIn) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Emails = append(e.Emails, in)
	return nil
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
