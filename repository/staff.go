package repository

import (
	"context"
)

// StaffMember is a staff account as the admin lists it.
type StaffMember struct {
	ID, Name, Email, Role string
	Disabled              bool
}

// Label is the person's name, or their email when they have none.
func (s StaffMember) Label() string {
	if s.Name != "" {
		return s.Name
	}
	return s.Email
}

// AdminStaff lists every staff account, disabled ones too, by name.
func (p *Postgres) AdminStaff(ctx context.Context) ([]StaffMember, error) {
	rows, err := p.q.AdminListStaff(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]StaffMember, 0, len(rows))
	for _, r := range rows {
		out = append(out, StaffMember{ID: r.ID, Name: r.Name, Email: r.Email, Role: r.Role, Disabled: r.DisabledAt != nil})
	}
	return out, nil
}
