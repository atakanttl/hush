package ctl

// Request is a single-line JSON command sent to a running hush instance.
type Request struct {
	Cmd  string   `json:"cmd"`
	Args []string `json:"args,omitempty"`
}

// Status describes the live playback and timer state of a hush instance.
type Status struct {
	State       string         `json:"state"`
	Preset      string         `json:"preset"`
	Modified    bool           `json:"modified"`
	Master      int            `json:"master"`
	Key         string         `json:"key"`
	Binaural    float64        `json:"binaural"`
	Warmth      int            `json:"warmth"`
	Focus       string         `json:"focus,omitempty"`
	Sleep       string         `json:"sleep,omitempty"`
	TodayCycles int            `json:"today_cycles,omitempty"`
	Levels      map[string]int `json:"levels"`
}

// Response is a single-line JSON reply returned by the hush control server.
type Response struct {
	OK      bool    `json:"ok"`
	Error   string  `json:"error,omitempty"`
	Message string  `json:"message,omitempty"`
	Status  *Status `json:"status,omitempty"`
}
