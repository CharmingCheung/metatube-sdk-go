package model

import "gorm.io/datatypes"

const FusionRecordsTableName = "fusion_records"

// FusionImageCandidate represents an ordered fallback image source from a specific provider.
type FusionImageCandidate struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Kind     string `json:"kind"` // big_cover, cover, big_thumb, thumb
}

// FusionRecord stores fusion provenance and ordered image fallback candidates alongside MovieInfo.
type FusionRecord struct {
	ID                   string                                     `json:"id" gorm:"primaryKey"`
	Number               string                                     `json:"number"`
	RulePattern          string                                     `json:"rule_pattern"`
	SourceIDs            datatypes.JSONType[map[string]string]      `json:"source_ids"`
	FieldSources         datatypes.JSONType[map[string]string]      `json:"field_sources"`
	CoverCandidates      datatypes.JSONSlice[FusionImageCandidate]  `json:"cover_candidates"`
	ThumbCandidates      datatypes.JSONSlice[FusionImageCandidate]  `json:"thumb_candidates"`
	WorkingCoverURL      string                                     `json:"working_cover_url"`
	WorkingCoverProvider string                                     `json:"working_cover_provider"`
	WorkingThumbURL      string                                     `json:"working_thumb_url"`
	WorkingThumbProvider string                                     `json:"working_thumb_provider"`
	TimeTracker          `json:"-"`
}

func (*FusionRecord) TableName() string {
	return FusionRecordsTableName
}
