package model

// FileDiff represents changes made to a single file.
type FileDiff struct {
	// Path is the file path relative to the repository root.
	Path string
	// Added is the number of added lines.
	Added int
	// Deleted is the number of deleted lines.
	Deleted int
	// IsBinary indicates if the file is binary.
	IsBinary bool
}

// FilePatch holds the unified diff text and metadata for a single file.
type FilePatch struct {
	// Path is the file path relative to the repository root.
	Path string
	// Diff contains the plain unified diff output (without ANSI escapes).
	Diff string
	// IsBinary indicates whether either side of the file is binary.
	IsBinary bool
	// Truncated indicates whether the diff was skipped or truncated due to size/line limits.
	Truncated bool
	// Message provides an informational status message (e.g., binary notice or truncation note).
	Message string
}
