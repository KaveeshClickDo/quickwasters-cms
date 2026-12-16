package admin

import (
	"context"

	"quickwasters-cms/repository"
)

// Store is the admin's database (repository.Postgres).
type Store interface {
	AdminCounts(ctx context.Context) (repository.AdminCounts, error)
	AdminCountNewEnquiries(ctx context.Context) (int, error)

	AdminBlogCategories(ctx context.Context) ([]repository.AdminCategory, error)
	AdminBlogCategory(ctx context.Context, id string) (repository.AdminCategory, error)
	AdminSaveBlogCategory(ctx context.Context, id string, in repository.CategoryInput) (string, error)
	AdminDeleteBlogCategory(ctx context.Context, id string) error

	AdminBlogs(ctx context.Context) ([]repository.AdminBlogRow, error)
	AdminBlog(ctx context.Context, id string) (*repository.AdminBlog, error)
	AdminSaveBlog(ctx context.Context, id string, in repository.BlogInput) (string, error)
	AdminSetBlogImage(ctx context.Context, id, url string) (string, error)
	AdminSaveBlogSEO(ctx context.Context, id string, in repository.SEOInput) error
	AdminDeleteBlog(ctx context.Context, id string) (string, error)

	AdminEnquiries(ctx context.Context, f repository.EnquiryFilter) (repository.AdminEnquiryPage, error)
	AdminEnquiryBoroughs(ctx context.Context) ([]string, error)
	AdminEnquiry(ctx context.Context, number int64) (*repository.AdminEnquiry, error)
	AdminSetEnquiryStatus(ctx context.Context, number int64, status, userID string) (bool, error)
	AdminAddEnquiryNote(ctx context.Context, number int64, userID, body string) error
	AdminRecordPrice(ctx context.Context, number int64, pence int32, userID, note string) (string, error)
	AdminDeleteEnquiry(ctx context.Context, id string) error

	AdminStaff(ctx context.Context) ([]repository.StaffMember, error)
	AdminRecordAudit(ctx context.Context, e repository.AuditEntry) error
	AdminAuditLog(ctx context.Context, f repository.AuditFilter) (repository.AuditPage, error)
}

var _ Store = (*repository.Postgres)(nil)
