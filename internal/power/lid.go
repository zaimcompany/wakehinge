package power

type LidStatus struct {
	LidProtection          bool   `json:"lidProtection"`
	LidProtectionAvailable bool   `json:"lidProtectionAvailable"`
	LidProtectionActive    bool   `json:"lidProtectionActive"`
	LidProtectionPending   bool   `json:"lidProtectionPending"`
	LidProtectionRestoring bool   `json:"lidProtectionRestoring"`
	LidProtectionError     string `json:"lidProtectionError,omitempty"`
}

type lidMode interface {
	Enable(bool)
	Update(protecting bool)
	Snapshot() LidStatus
	Close()
}
