package auth

// Staff roles, as in users.role. Customers have no accounts.
const (
	RoleOwner  = "owner"
	RoleOffice = "office"
	RoleWriter = "writer"
	RoleCrew   = "crew"
)

// Roles are the staff roles, in the order screens list them.
var Roles = []string{RoleOwner, RoleOffice, RoleWriter, RoleCrew}

// Access is the roles that may use a part of the admin.
type Access []string

// What each part of the admin is open to. Every admin address names one of these.
var (
	// AnyStaff: the dashboard, and each person's own account.
	AnyStaff = Access{RoleOwner, RoleOffice, RoleWriter, RoleCrew}
	// Inbox: the enquiries, their statuses and notes, the price emails and the customers' photos.
	Inbox = Access{RoleOwner, RoleOffice}
	// Blog: the posts and their categories.
	Blog = Access{RoleOwner, RoleWriter}
	// Gallery: the gallery's photos of jobs. The crew upload them, and see and may delete their own until they're
	// published; the office and the owner see every one.
	Gallery = Access{RoleOwner, RoleOffice, RoleCrew}
	// GalleryCheck: checking the gallery's photos, then publishing or deleting them.
	GalleryCheck = Access{RoleOwner, RoleOffice}
	// OwnerOnly: exporting and deleting enquiries, which hold customers' details, and the staff accounts.
	OwnerOnly = Access{RoleOwner}
)

// May reports whether the user's role is one the access allows. A nil user may use nothing.
func (u *User) May(a Access) bool {
	if u == nil {
		return false
	}
	for _, r := range a {
		if u.Role == r {
			return true
		}
	}
	return false
}

// KnownRole reports whether role is one of the staff roles.
func KnownRole(role string) bool { return (&User{Role: role}).May(AnyStaff) }
