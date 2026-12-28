package model

import "time"

// FileChangeStatus represents the kind of change made to a file.
type FileChangeStatus string

const (
	// FileStatusUnknown indicates an unspecified change status.
	FileStatusUnknown FileChangeStatus = ""
	// FileStatusAdded indicates a newly added file.
	FileStatusAdded FileChangeStatus = "A"
	// FileStatusModified indicates a modified file.
	FileStatusModified FileChangeStatus = "M"
	// FileStatusDeleted indicates a deleted file.
	FileStatusDeleted FileChangeStatus = "D"
)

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
	// Status indicates whether the file was added ("A"), modified ("M"), or deleted ("D").
	Status FileChangeStatus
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

// BlameLine holds commit authorship metadata for a single source line.
type BlameLine struct {
	// Hash is the shortened commit hash (e.g., 7 hex chars).
	Hash string
	// FullHash is the full 40-char commit SHA-1 hex string.
	FullHash string
	// AuthorName is the author display name.
	AuthorName string
	// Date is the commit timestamp for this line.
	Date time.Time
}

// SourceBlameLine represents a single line of a file in full-file blame view.
type SourceBlameLine struct {
	// LineNo is the 1-based line number in the displayed source file.
	LineNo int
	// Text is the raw source line text (without trailing newline).
	Text string
	// Blame holds authorship metadata for committed lines.
	Blame BlameLine
	// IsLocal indicates an uncommitted added or modified line in working-tree mode.
	IsLocal bool
}

// CommitInfo holds commit metadata and message for the TUI commit detail panel.
type CommitInfo struct {
	// Hash is the full commit SHA-1 hex string.
	Hash string
	// ShortHash is the shortened commit hash (7 chars).
	ShortHash string
	// AuthorName is the author display name.
	AuthorName string
	// AuthorEmail is the author email address.
	AuthorEmail string
	// Date is the author timestamp.
	Date time.Time
	// Message is the full commit message (subject + body).
	Message string
}

// FileBlame holds blame results for a single file (both diff-line mapping and full-file view).
type FileBlame struct {
	// Path is the file path relative to the repository root.
	Path string
	// OldLines contains blame lines for HEAD (working tree mode) or FromCommit (commit diff mode).
	OldLines []BlameLine
	// NewLines contains blame lines for ToCommit (empty in working tree mode).
	NewLines []BlameLine
	// SourceLines contains the full source file annotated with blame for full-file blame view.
	SourceLines []SourceBlameLine
	// IsWorkingTree indicates whether the target side is the uncommitted working tree.
	IsWorkingTree bool
	// IsDeleted indicates whether the target side is deleted and SourceLines fell back to the base commit.
	IsDeleted bool
	// IsBinary indicates whether the file is binary (blame skipped).
	IsBinary bool
	// Skipped indicates whether blame was skipped due to size/line limits.
	Skipped bool
	// Message provides an informational status message (e.g., skip reason or binary notice).
	Message string
}

// LogEntry holds metadata, message, and optional commit-level statistics for a single commit.
type LogEntry struct {
	// Hash is the full commit SHA-1 hex string.
	Hash string
	// ShortHash is the shortened commit hash (7 chars).
	ShortHash string
	// AuthorName is the author display name.
	AuthorName string
	// AuthorEmail is the author email address.
	AuthorEmail string
	// Date is the author timestamp.
	Date time.Time
	// Subject is the first line of the commit message.
	Subject string
	// Message is the full commit message (subject + body).
	Message string
	// FilesChanged is the total number of files changed across the entire commit.
	FilesChanged int
	// Added is the total number of added lines across the entire commit.
	Added int
	// Deleted is the total number of deleted lines across the entire commit.
	Deleted int
	// StatsLoaded indicates whether FilesChanged/Added/Deleted were populated.
	StatsLoaded bool
	// IsMerge indicates whether the commit has two or more parent commits.
	IsMerge bool
}

// PathLog holds commit history entries for a repository path (root, directory, or file).
type PathLog struct {
	// Path is the normalized repository-relative path ("" for repository root).
	Path string
	// IsDir indicates whether Path represents a directory (or repository root).
	IsDir bool
	// Entries holds commits ordered by committer time (newest first).
	Entries []LogEntry
	// Truncated indicates whether more commits exist beyond the configured limit.
	Truncated bool
	// HasStats indicates whether Entries were loaded with commit-level statistics.
	HasStats bool
	// Message provides an informational status message (e.g., empty history notice).
	Message string
}

// CommitFilesReport holds repository-wide file changes and metadata for a single commit drill-down.
type CommitFilesReport struct {
	// Commit holds the metadata and full message for the inspected commit.
	Commit CommitInfo
	// IsMerge indicates whether the commit has two or more parents (diffed against 1st parent).
	IsMerge bool
	// ParentCount is the number of parent commits.
	ParentCount int
	// Tree holds the hierarchical tree of changed files across the entire repository.
	Tree *TreeReport
	// TotalMatched is the total number of changed entries before any truncation cap.
	TotalMatched int
	// Truncated indicates whether entries were capped due to the configured file limit.
	Truncated bool
	// Message provides an informational status message (e.g., truncation or empty notice).
	Message string
}
