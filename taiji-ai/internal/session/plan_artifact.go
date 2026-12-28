package session

// PlanArtifact is the persisted, reviewable plan for a session.
type PlanArtifact struct {
	Goal            string   `json:"goal,omitempty"`
	TargetFiles     []string `json:"target_files,omitempty"`
	Steps           []string `json:"steps,omitempty"`
	Risks           []string `json:"risks,omitempty"`
	Markdown        string   `json:"markdown,omitempty"`
	DecisionProfile string   `json:"decision_profile,omitempty"`
}
