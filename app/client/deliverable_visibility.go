package client

// ShownDeliverable reports whether a deliverable is visible before applying
// page filters. Other files are visible only when explicitly included.
func ShownDeliverable(d Deliverable, includeOther bool) bool {
	return !d.Hidden && (d.Presented || includeOther)
}
