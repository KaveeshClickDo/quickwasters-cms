package admin

import (
	"context"
	"time"

	"quickwasters-cms/auth"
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
	AdminPublishBlog(ctx context.Context, id string, at time.Time) error
	AdminUnpublishBlog(ctx context.Context, id string) error
	AdminBlogPreview(ctx context.Context, id string) (*repository.Blog, error)
	AdminBlogPages(ctx context.Context, id string) (*repository.PostPages, error)
	AdminSetBlogImage(ctx context.Context, id, url, alt string) (string, error)
	AdminSetBlogImageAlt(ctx context.Context, id, alt string) error
	AdminSaveBlogSEO(ctx context.Context, id string, in repository.SEOInput) error
	AdminDeleteBlog(ctx context.Context, id string) (cover string, pictures []string, err error)
	AdminAddMedia(ctx context.Context, m repository.MediaInput) error

	AdminEnquiries(ctx context.Context, f repository.EnquiryFilter) (repository.AdminEnquiryPage, error)
	AdminPricesWaiting(ctx context.Context, n int) ([]repository.AdminPriceWaiting, error)
	AdminEnquiryBoroughs(ctx context.Context) ([]string, error)
	AdminEnquiry(ctx context.Context, number int64) (*repository.AdminEnquiry, error)
	AdminSetEnquiryStatus(ctx context.Context, number int64, status, userID string) (bool, error)
	AdminAddEnquiryNote(ctx context.Context, number int64, userID, body string) error
	AdminEnquiryEmails(ctx context.Context, number int64) ([]repository.EnquiryEmail, error)
	AdminEmails(ctx context.Context, f repository.EmailFilter) (repository.EmailPage, error)
	AdminSettings(ctx context.Context) (repository.Settings, error)
	AdminSetOfficeEmails(ctx context.Context, emails []string, by string) error
	AdminSetAISwitches(ctx context.Context, search, training bool, by string) error
	Availability(ctx context.Context) (repository.Availability, error)
	AdminGalleryItems(ctx context.Context, f repository.GalleryFilter) (repository.GalleryPage, error)
	AdminGalleryItem(ctx context.Context, id string) (repository.GalleryItem, error)
	AdminAddGalleryItem(ctx context.Context, in repository.GalleryInput) (string, error)
	AdminUpdateGalleryItem(ctx context.Context, id, title, area string) error
	AdminPublishGalleryItem(ctx context.Context, id string) (bool, error)
	AdminDeleteGalleryItem(ctx context.Context, id string) ([]string, error)
	AdminCountGalleryDrafts(ctx context.Context) (int, error)
	AdminSetAvailability(ctx context.Context, a repository.Availability, by string) error
	AdminRedirects(ctx context.Context, f repository.RedirectFilter) (repository.RedirectPage, error)
	AdminRedirect(ctx context.Context, id string) (repository.AdminRedirect, error)
	AdminSaveRedirect(ctx context.Context, id string, in repository.RedirectInput) (string, error)
	AdminDeleteRedirect(ctx context.Context, id string) error
	AdminMovePostAddress(ctx context.Context, oldPath, newPath, note string) (string, error)
	AdminRedirectClash(ctx context.Context, from, to, except string) (repository.RedirectClash, error)
	AdminPostOrCategoryAt(ctx context.Context, path string) (bool, error)
	AdminUnsentEmails(ctx context.Context) (repository.UnsentEmails, error)
	AdminRetryEmail(ctx context.Context, number int64, id string) (string, error)
	AdminRecordPrice(ctx context.Context, number int64, pence int32, userID, note string) (string, error)
	AdminDeleteEnquiry(ctx context.Context, id string) error

	AdminRecordAudit(ctx context.Context, e repository.AuditEntry) error
	AdminAuditLog(ctx context.Context, f repository.AuditFilter) (repository.AuditPage, error)

	AdminStaff(ctx context.Context) ([]repository.StaffMember, error)
	AdminStaffMember(ctx context.Context, id string) (repository.StaffMember, error)
	AdminInviteStaff(ctx context.Context, in repository.StaffInput, tokenHash []byte, expires, now time.Time) (string, error)
	AdminNewLink(ctx context.Context, userID, purpose string, tokenHash []byte, expires, now time.Time) error
	AdminUpdateStaff(ctx context.Context, id string, in repository.StaffInput) error
	AdminDisableStaff(ctx context.Context, id string) error
	AdminEnableStaff(ctx context.Context, id string) error
	AdminUnlockStaff(ctx context.Context, id string, now time.Time) error

	// The links emailed to set a password, used signed out.
	LinkAccount(ctx context.Context, tokenHash []byte, purpose string, now time.Time) (auth.User, time.Time, error)
	UseLink(ctx context.Context, tokenHash []byte, purpose, passwordHash string, now time.Time) (auth.User, error)

	// Two-step login.
	AdminTwoStep(ctx context.Context, userID string) (repository.TwoStep, error)
	AdminSetPendingSecret(ctx context.Context, userID, sealed string) error
	AdminEnableTwoStep(ctx context.Context, userID string, step int64, recovery [][]byte, sessionHash []byte, now time.Time) error
	AdminPassWithCode(ctx context.Context, userID string, step int64, sessionHash []byte, now time.Time) (bool, error)
	AdminPassWithRecoveryCode(ctx context.Context, userID string, codeHash, sessionHash []byte, now time.Time) (bool, error)
	AdminNewRecoveryCodes(ctx context.Context, userID string, recovery [][]byte) error
	AdminResetTwoStep(ctx context.Context, userID string) error

	// Each person's own account.
	AdminDevices(ctx context.Context, userID string, now time.Time) ([]repository.Device, error)
	AdminSetName(ctx context.Context, id, name string) error
	AdminPasswordHash(ctx context.Context, id string) (string, error)
	AdminSetPassword(ctx context.Context, id, passwordHash string, keep []byte) error
}

var _ Store = (*repository.Postgres)(nil)
