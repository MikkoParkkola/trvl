package providers

import (
	"fmt"
	"time"
)

// OfferedProvider is the one shipped, off-by-default provider that hotel
// searches offer to switch on (#912). OpenStreetMap stays docs-only: it returns
// map points, not bookable stays.
const OfferedProvider = "airbnb"

// ConsentNotice is the single consent text for shipped providers, shown by the
// CLI enable command, the CLI offer and the MCP offer alike.
func ConsentNotice(domain string) string {
	return fmt.Sprintf("trvl would read pages from %s on your behalf. That site's robots.txt or terms of use\n"+
		"may not allow automated access; switching it on means you take responsibility for following them.", domain)
}

// PendingOffer returns the offered provider while the user has not answered:
// shipped, not enabled, and no consent record (granted or declined). Nil once
// answered, and for registries that do not run shipped definitions. A long-lived
// process (the MCP server) re-reads the state file first, so an answer given in
// another process (`trvl providers enable airbnb` in a terminal) counts at once.
func (r *Registry) PendingOffer() *ProviderConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.sourceOnly {
		return nil
	}
	if err := r.loadSourceState(); err != nil || !r.offerPendingLocked() {
		return nil
	}
	return cloneSourceConfigForRead(r.configs[OfferedProvider])
}

func (r *Registry) offerPendingLocked() bool {
	cfg := r.configs[OfferedProvider]
	return r.sourceOnly && cfg != nil && !r.enabled[OfferedProvider] && cfg.Consent == nil
}

// AnswerOffer records the user's answer to the first-search offer. Yes enables
// the provider with a granted consent record, as `trvl providers enable` does;
// no keeps it off and records a declined consent so the offer is not repeated.
// It re-reads the state file first and writes only while the offer is still
// open, so a late answer never overwrites a newer enable or disable made by
// another process or another search.
func (r *Registry) AnswerOffer(id string, yes bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.sourceOnly || r.configs[id] == nil {
		return fmt.Errorf("providers: %s is not a shipped provider", id)
	}
	if err := r.loadSourceState(); err != nil {
		return err
	}
	cfg := r.configs[id]
	if r.enabled[id] || cfg.Consent != nil {
		return nil
	}
	answered := *cfg
	answered.Consent = &ConsentRecord{Granted: yes, Timestamp: time.Now(), Domain: cfg.EndpointDomain()}
	return r.saveSourceStateLocked(&answered, yes)
}

// DisableAndDecline turns a shipped provider off and records a declined
// consent in one write: what `trvl providers disable` means for the offered
// provider, so a concurrent late yes cannot slip in between two writes.
func (r *Registry) DisableAndDecline(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cfg := r.configs[id]
	if !r.sourceOnly || cfg == nil {
		return fmt.Errorf("providers: %s is not a shipped provider", id)
	}
	previousEnabled, previousConsent := r.enabled[id], cfg.Consent
	r.enabled[id] = false
	cfg.Consent = &ConsentRecord{Granted: false, Timestamp: time.Now(), Domain: cfg.EndpointDomain()}
	if err := r.persistSourceStateLocked(); err != nil {
		r.enabled[id], cfg.Consent = previousEnabled, previousConsent
		return err
	}
	return nil
}
