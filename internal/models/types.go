package models

import "time"

// TimelineGranularity menentukan kelemahan bucket timeline aktivitas commit.
type TimelineGranularity string

const (
	// GranularityDaily mengelompokkan commit per hari.
	GranularityDaily TimelineGranularity = "daily"
	// GranularityWeekly mengelompokkan commit per minggu.
	GranularityWeekly TimelineGranularity = "weekly"
	// GranularityMonthly mengelompokkan commit per bulan.
	GranularityMonthly TimelineGranularity = "monthly"
)

type RepoInfo struct {
	Path      string    `json:"path"`
	Branch    string    `json:"branch"`
	HeadOID   string    `json:"head_oid"`
	Detached  bool      `json:"detached"`
	Unborn    bool      `json:"unborn"`
	IsDirty   bool      `json:"is_dirty"`
	Changes   []string  `json:"changes"`
	CheckedAt time.Time `json:"checked_at"`
}

type CommitRecord struct {
	Hash         string    `json:"hash"`
	Author       string    `json:"author"`
	Email        string    `json:"email"`
	Date         time.Time `json:"date"`
	Subject      string    `json:"subject"`
	IsMerge      bool      `json:"is_merge"`
	Files        []string  `json:"files"`
	LinesAdded   int       `json:"lines_added"`
	LinesDeleted int       `json:"lines_deleted"`
}

type AuthorActivity struct {
	Name        string `json:"name"`
	Email       string `json:"email"`
	CommitCount int    `json:"commit_count"`
}

type FileChangeFrequency struct {
	Path        string `json:"path"`
	ChangeCount int    `json:"change_count"`
}

// CommitSummary adalah model ringkas untuk daftar commit terbaru. Tidak
// menyimpan slice Files penuh, hanya jumlahnya (FileCount).
type CommitSummary struct {
	Hash         string    `json:"hash"`
	ShortHash    string    `json:"short_hash"`
	Author       string    `json:"author"`
	Email        string    `json:"email"`
	Date         time.Time `json:"date"`
	Subject      string    `json:"subject"`
	IsMerge      bool      `json:"is_merge"`
	FileCount    int       `json:"file_count"`
	LinesAdded   int       `json:"lines_added"`
	LinesDeleted int       `json:"lines_deleted"`
}

// ExtensionStat adalah statistik distribusi ekstensi file.
type ExtensionStat struct {
	Extension   string `json:"extension"`
	FileCount   int    `json:"file_count"`
	CommitCount int    `json:"commit_count"`
}

// TimeBucket adalah bucket commit dalam satu periode timeline aktivitas.
type TimeBucket struct {
	Period      string `json:"period"`
	CommitCount int    `json:"commit_count"`
}

// HourDist adalah distribusi commit per jam (0-23).
type HourDist struct {
	Hour        int     `json:"hour"`
	CommitCount int     `json:"commit_count"`
	Percent     float64 `json:"percent"`
}

// DayOfWeekDist adalah distribusi commit per hari dalam seminggu.
type DayOfWeekDist struct {
	Day         string  `json:"day"`
	CommitCount int     `json:"commit_count"`
	Percent     float64 `json:"percent"`
}

// ActivityTimeline adalah timeline aktivitas commit dengan granularitas,
// bucket periode, distribusi jam, dan distribusi hari dalam seminggu.
type ActivityTimeline struct {
	Granularity TimelineGranularity `json:"granularity"`
	Buckets     []TimeBucket        `json:"buckets"`
	ByHour      []HourDist          `json:"by_hour"`
	ByDayOfWeek []DayOfWeekDist     `json:"by_day_of_week"`
}

type ActivitySummary struct {
	Repo                  RepoInfo              `json:"repo"`
	TotalCommits          int                   `json:"total_commits"`
	Since                 *time.Time            `json:"since"`
	Until                 *time.Time            `json:"until"`
	SinceInput            string                `json:"since_input"`
	UntilInput            string                `json:"until_input"`
	LastInput             string                `json:"last_input"`
	AuthorFilter          string                `json:"author_filter"`
	PathFilter            string                `json:"path_filter"`
	NoMerges              bool                  `json:"no_merges"`
	NumStat               bool                  `json:"numstat"`
	LinesAdded            int                   `json:"lines_added"`
	LinesDeleted          int                   `json:"lines_deleted"`
	Authors               []AuthorActivity      `json:"authors"`
	TopFiles              []FileChangeFrequency `json:"top_files"`
	ExtensionDistribution []ExtensionStat       `json:"extension_distribution"`
	RecentCommits         []CommitSummary       `json:"recent_commits"`
	Timeline              ActivityTimeline      `json:"timeline"`
	LatestCommit          *CommitRecord         `json:"latest_commit"`
	GeneratedAt           time.Time             `json:"generated_at"`
}

type ReportOptions struct {
	RepoPath   string `json:"repo_path"`
	Since      string `json:"since"`
	Until      string `json:"until"`
	Last       string `json:"last"`
	Author     string `json:"author"`
	Path       string `json:"path"`
	NoMerges   bool   `json:"no_merges"`
	NumStat    bool   `json:"numstat"`
	Format     string `json:"format"`
	OutputPath string `json:"output_path"`
	Force      bool   `json:"force"`
	Limit      int    `json:"limit"`
}

type CommandResult struct {
	ExitCode int    `json:"exit_code"`
	Message  string `json:"message"`
}
