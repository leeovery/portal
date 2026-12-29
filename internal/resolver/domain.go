package resolver

// Domain discriminates an open target and a resolver result. The underlying
// strings of the result domains are the decision-log domain attr values verbatim;
// DomainBare, DomainGlob and DomainResuming are routing-only and emit no log line.
type Domain string

const (
	DomainBare    Domain = "bare"
	DomainSession Domain = "session"
	DomainPath    Domain = "path"
	DomainAlias   Domain = "alias"
	DomainZoxide  Domain = "zoxide"
	// DomainResuming is a session found by a word of its resume command.
	DomainResuming Domain = "resuming"

	DomainKept Domain = "kept"
	DomainGlob Domain = "glob"
	DomainMiss Domain = "miss"
)

func (d Domain) String() string {
	return string(d)
}
