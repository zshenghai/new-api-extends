package model

// A private report has one durable cursor. Advancing it and updating all of
// the segment's groups in one transaction fences stale or duplicate runners.
type CostReport struct {
	ID        string  `gorm:"primaryKey;size:40"`
	ActiveKey *string `gorm:"size:64;uniqueIndex"`
	OwnerID   int     `gorm:"not null;index:idx_cost_owner,priority:1"`
	CreatedAt int64   `gorm:"index:idx_cost_owner,priority:2;autoCreateTime:false"`
	ExpiresAt int64   `gorm:"index"`
	Status    string  `gorm:"size:16;index"`
	Segments  int
	Filter    []byte
	Snapshot  []byte
	Cursor    []byte
	Summary   []byte
}

func (CostReport) TableName() string { return "extend_cost_reports" }

type CostReportGroup struct {
	ID        int64  `gorm:"primaryKey"`
	ReportID  string `gorm:"size:40;not null;uniqueIndex:uq_cost_bucket,priority:1;index:idx_cost_page,priority:1"`
	Bucket    string `gorm:"size:64;not null;uniqueIndex:uq_cost_bucket,priority:2"`
	Dimension string `gorm:"size:16;not null;index:idx_cost_page,priority:2"`
	Day       string `gorm:"size:10;index:idx_cost_page,priority:3"`
	Payload   []byte `gorm:"not null"`
}

func (CostReportGroup) TableName() string { return "extend_cost_report_groups" }
