package market

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/PolarBaeJr/market-tracker/bot/internal/store"
)

// These back both the CLI and the slash commands. Each returns text to show.

func unknown(id string) error { return fmt.Errorf("unknown instrument id: %s", id) }

func (m *Market) SetHolding(id string, shares, cost float64, notes string) (string, error) {
	i, err := m.Store.Instrument(id)
	if err != nil {
		return "", err
	}
	if i == nil {
		return "", unknown(id)
	}
	if err := m.Store.SaveHolding(id, shares, cost, notes); err != nil {
		return "", err
	}
	return strings.TrimSpace(fmt.Sprintf("holding set: %s (%s) = %g @ %g %s", i.Name, id, shares, cost, i.Currency)), nil
}

func (m *Market) RemoveHolding(id string) (string, error) {
	ok, err := m.Store.DeleteHolding(id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("no holding for %s", id)
	}
	return "holding removed: " + id, nil
}

func (m *Market) ListHoldings() (string, error) {
	list, err := m.Store.Holdings()
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "(no holdings)", nil
	}
	out := []string{"holdings:"}
	for _, h := range list {
		out = append(out, fmt.Sprintf("  %-22s %10g @ %10g %-3s  id=%s", h.Name, h.Shares, h.CostBasis, h.Currency, h.ID))
	}
	return strings.Join(out, "\n"), nil
}

func (m *Market) AddInstrument(i store.Instrument) (string, error) {
	if i.ID == "" || i.Kind == "" || i.Symbol == "" {
		return "", errors.New("id, kind and symbol are required")
	}
	switch i.Source {
	case "stooq", "yfinance", "coingecko", "twelvedata":
	default:
		return "", fmt.Errorf("unknown source %q (use yfinance, stooq, coingecko or twelvedata)", i.Source)
	}
	i.Name, i.Enabled = cmp.Or(i.Name, i.Symbol), true
	if err := m.Store.SaveInstrument(i); err != nil {
		return "", err
	}
	return fmt.Sprintf("instrument added/updated: %s (%s)", i.Name, i.ID), nil
}

// ChangeInstrument applies remove, disable or enable.
func (m *Market) ChangeInstrument(action, id string) (string, error) {
	var ok bool
	var err error
	switch action {
	case "remove":
		ok, err = m.Store.DeleteInstrument(id)
	case "disable", "enable":
		ok, err = m.Store.SetInstrumentEnabled(id, action == "enable")
	default:
		return "", fmt.Errorf("unknown action %q", action)
	}
	if err != nil {
		return "", err
	}
	if !ok {
		return "", unknown(id)
	}
	return fmt.Sprintf("instrument %sd: %s", action, id), nil
}

func (m *Market) ListInstruments() (string, error) {
	list, err := m.Store.Instruments(false)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "(no instruments)", nil
	}
	out := []string{"instruments:"}
	for _, i := range list {
		status, digest := "off", "  "
		if i.Enabled {
			status = "on "
		}
		if i.IncludeInDigest {
			digest = "📊"
		}
		out = append(out, fmt.Sprintf("  [%s] %s %-22s %-3s %-8s %-10s id=%s", status, digest, i.Name, i.Currency, i.Kind, i.Source, i.ID))
	}
	return strings.Join(out, "\n"), nil
}
