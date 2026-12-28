package updater

// AddInput is the input for adding or replacing a custom section.
type AddInput struct {
	ID      string
	Label   string
	Require string
	Steps   []string
}

// ConfigDoc is the YAML schema version 1 document.
type ConfigDoc struct {
	Version  int           `yaml:"version"`
	Disabled []string      `yaml:"disabled,omitempty"`
	Sections []SectionSpec `yaml:"sections,omitempty"`
}

// SectionSpec describes one section in YAML.
type SectionSpec struct {
	ID          string     `yaml:"id"`
	Enabled     *bool      `yaml:"enabled,omitempty"`
	Label       string     `yaml:"label,omitempty"`
	Platform    []string   `yaml:"platform,omitempty"`
	Require     string     `yaml:"require,omitempty"`
	Sudo        bool       `yaml:"sudo,omitempty"`
	Interactive bool       `yaml:"interactive,omitempty"`
	Special     string     `yaml:"special,omitempty"`
	OS          bool       `yaml:"os,omitempty"`
	Steps       []StepSpec `yaml:"steps,omitempty"`
}

// StepSpec describes one command step in YAML.
type StepSpec struct {
	Run        string            `yaml:"run"`
	BestEffort bool              `yaml:"best_effort,omitempty"`
	OKCodes    []int             `yaml:"ok_codes,omitempty"`
	OKPatterns []string          `yaml:"ok_patterns,omitempty"`
	Env        map[string]string `yaml:"env,omitempty"`
}
