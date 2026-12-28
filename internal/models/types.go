package models

import "time"

type RepoInfo struct {
	Path      string
	Branch    string
	HeadOID   string
	Detached  bool
	Unborn    bool
	IsDirty   bool
	Changes   []string
	CheckedAt time.Time
}

type CommitRecord struct {
	Hash    string
	Author  string
	Email   string
	Date    time.Time
	Subject string
	IsMerge bool
	Files   []string
}

type AuthorActivity struct {
	Name        string
	Email       string
	CommitCount int
}

type FileChangeFrequency struct {
	Path        string
	ChangeCount int
}

type ActivitySummary struct {
	Repo         RepoInfo
	TotalCommits int
	Since        *time.Time
	Until        *time.Time
	SinceInput   string
	UntilInput   string
	Authors      []AuthorActivity
	TopFiles     []FileChangeFrequency
	LatestCommit *CommitRecord
	GeneratedAt  time.Time
}

type ReportOptions struct {
	RepoPath   string
	Since      string
	Until      string
	OutputPath string
	Force      bool
	Limit      int
}

type CommandResult struct {
	ExitCode int
	Message  string
}
