package scanner

// SortsBefore reports whether nm comes before other when sorting by key, which
// is size, date, name or path. Sizes and dates sort in descending order.
func (nm *NodeModule) SortsBefore(other *NodeModule, key string) bool {
	switch key {
	case "date":
		return nm.LastModified.After(other.LastModified)
	case "name":
		return nm.ParentName < other.ParentName
	case "path":
		return nm.Path < other.Path
	default:
		return nm.Size > other.Size
	}
}
