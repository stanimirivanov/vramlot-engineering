package verify

type Report struct {
	Snapshot           *Snapshot      `json:"snapshot,omitempty"`
	Acceptance         *Verdict       `json:"acceptance,omitempty"`
	SchemaVersion      int            `json:"schemaVersion"`
	EngineeringVersion string         `json:"engineeringVersion"`
	Command            string         `json:"command,omitempty"`
	ExitCode           int            `json:"exitCode"`
	Message            string         `json:"message,omitempty"`
	Root               string         `json:"root,omitempty"`
	ManifestSchema     int            `json:"manifestSchema,omitempty"`
	Plan               []CheckInfo    `json:"plan,omitempty"`
	Provider           *ProviderState `json:"provider,omitempty"`
	Scope              string         `json:"scope,omitempty"`
	Inputs             *Inputs        `json:"inputs,omitempty"`
	Checks             []Outcome      `json:"checks,omitempty"`
	Summary            *Summary       `json:"summary,omitempty"`
}

// Keep consumer arguments out of both output formats.
type CheckInfo struct {
	RequiresProvider bool     `json:"requiresProvider,omitempty"`
	TestSource       string   `json:"testSource,omitempty"`
	RequiredTests    []string `json:"requiredTests,omitempty"`
	ID               string   `json:"id"`
	Executable       string   `json:"executable"`
	ArgumentCount    int      `json:"argumentCount"`
	TimeoutMS        int      `json:"timeoutMs"`
	After            string   `json:"after,omitempty"`
}

func (p *Plan) Describe() []CheckInfo {
	var infos []CheckInfo
	for _, c := range p.Checks {
		infos = append(infos, CheckInfo{
			ID: c.ID, Executable: c.Command[0], ArgumentCount: len(c.Command) - 1,
			TimeoutMS: c.TimeoutMS, After: c.After,
			TestSource: c.TestSource, RequiredTests: c.RequiredTests, RequiresProvider: c.RequiresProvider,
		})
	}
	return infos
}
