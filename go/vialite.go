package vialite

import (
	"errors"
	"log/slog"
	"time"
)

// Mode selects how vialite is executed.
type Mode int

const (
	// ModeEmbedded loads libvialite through purego and calls the C ABI in-process.
	ModeEmbedded Mode = iota
	// ModeSubprocess starts the vialite native binary as a child process.
	ModeSubprocess
)

// ForwardingMode tells vialite which Gate backend forwarding scheme must be preserved.
type ForwardingMode string

const (
	ForwardingNone     ForwardingMode = "none"
	ForwardingLegacy   ForwardingMode = "legacy"
	ForwardingVelocity ForwardingMode = "velocity"
)

// Options configures a Server.
type Options struct {
	Mode Mode

	// GateProtocol is the protocol Gate speaks to vialite. Empty defaults to "auto".
	GateProtocol string
	// Bind is the native runtime's internal loopback bind address.
	Bind string

	LibraryPath string
	BinaryPath  string

	Version string
	Mirror  string
	Offline bool

	Logger          *slog.Logger
	RestartPolicy   *RestartPolicy
	ShutdownTimeout time.Duration

	// AllowDynamicBackends permits startup without static backends so callers can
	// register translated backends at runtime.
	AllowDynamicBackends bool
	Backends             []Backend

	// MaxDynamicBackends bounds how many dynamic-backend runtime processes may
	// be in flight at once: children that are still starting, waiting for their
	// listener, or live. Zero means unlimited.
	//
	// Every dynamic backend is its own native runtime process, so this is the
	// knob that bounds the caller's footprint: with it set, the worst case is
	// MaxDynamicBackends runtimes (see DynamicBackendMemoryMB for each one's
	// managed memory) instead of one runtime per registration that arrives.
	// Additions beyond the limit fail with ErrDynamicBackendsExhausted.
	MaxDynamicBackends int

	// DynamicBackendMemoryMB caps the managed heap and direct memory of each
	// dynamic-backend runtime process (0 leaves the runtime's own default,
	// which for the GraalVM native image is a fixed share of the host's memory
	// per process, multiplied by the arenas of every CPU it detects).
	//
	// Measured on vialite-linux-amd64 v0.3.13, one connect-session backend,
	// idle: default Pss 204 MB (anon 116 MB, file 88 MB, 392 fds); with 128 here
	// Pss 148 MB (anon 60 MB, 19 fds). The file-backed ~88 MB are the native
	// image's own code pages and do not change with this value.
	DynamicBackendMemoryMB int

	// ReserveLoopbackAddress lets the embedding process reserve the loopback
	// address a dynamic subprocess backend is told to bind, so every dynamically
	// allocated listener in that process comes from one allocator. Returning a
	// nil release function is allowed and means "nothing to release".
	//
	// The address must be exclusively this backend's until the release function is
	// called; the package calls it exactly once, when the runtime no longer uses
	// the address. When nil, the package allocates from its own non-ephemeral
	// range (20000-29999) and never from the kernel's ephemeral range.
	ReserveLoopbackAddress func(host string) (addr string, release func(), err error)
}

// Backend describes a translated backend server.
type Backend struct {
	Name       string
	Address    string
	Version    string
	Detect     bool
	Forwarding ForwardingMode
}

// RestartPolicy controls subprocess restart behavior.
type RestartPolicy struct {
	MinBackoff time.Duration
	MaxBackoff time.Duration
	MaxRetries int
}

var (
	ErrInvalidMode                = errors.New("vialite: invalid mode")
	ErrBackendRequired            = errors.New("vialite: at least one backend is required")
	ErrBackendNameRequired        = errors.New("vialite: backend name is required")
	ErrDuplicateBackend           = errors.New("vialite: duplicate backend name")
	ErrBackendAddressRequired     = errors.New("vialite: backend address is required")
	ErrInvalidBackendAddress      = errors.New("vialite: invalid backend address")
	ErrInvalidForwardingMode      = errors.New("vialite: invalid forwarding mode")
	ErrNotStarted                 = errors.New("vialite: server not started")
	ErrAlreadyStarted             = errors.New("vialite: server already started")
	ErrNotReady                   = errors.New("vialite: server not ready")
	ErrBackendNotFound            = errors.New("vialite: backend not found")
	ErrDynamicBackendsUnsupported = errors.New("vialite: dynamic backends are unsupported")
	// ErrDynamicBackendsExhausted reports that a dynamic backend was refused
	// because MaxDynamicBackends runtime processes were already in use. Callers
	// can retry once a dynamic backend is removed, or fail the registration.
	ErrDynamicBackendsExhausted    = errors.New("vialite: dynamic backend capacity exhausted")
	ErrInvalidDynamicBackendLimit  = errors.New("vialite: invalid dynamic backend limit")
	ErrInvalidDynamicBackendMemory = errors.New("vialite: invalid dynamic backend memory limit")
	ErrNoBinary                    = errors.New("vialite: native binary not found")
	ErrNoLibrary                   = errors.New("vialite: native library not found")
	ErrUnsupportedEmbeddedMode     = errors.New("vialite: embedded mode is unsupported on this platform")
	ErrInvalidChecksum             = errors.New("vialite: invalid checksum")
)
