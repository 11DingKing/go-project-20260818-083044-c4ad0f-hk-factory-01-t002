package version

import (
	"encoding/json"
	"fmt"
)

// MigrateTariffV1ToV2 adds the currency field that was introduced in v2.
func MigrateTariffV1ToV2(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal tariff v1: %w", err)
	}
	if _, ok := raw["currency"]; !ok {
		raw["currency"] = "CNY"
	}
	if _, ok := raw["schema_version"]; !ok {
		raw["schema_version"] = 2
	} else {
		raw["schema_version"] = 2
	}
	return json.Marshal(raw)
}

// ReverseTariffV2ToV1 removes the currency field.
func ReverseTariffV2ToV1(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal tariff v2: %w", err)
	}
	delete(raw, "currency")
	raw["schema_version"] = 1
	return json.Marshal(raw)
}

// MigrateTariffV2ToV3 adds the discount_rules array.
func MigrateTariffV2ToV3(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal tariff v2: %w", err)
	}
	if _, ok := raw["discount_rules"]; !ok {
		raw["discount_rules"] = []any{}
	}
	raw["schema_version"] = 3
	return json.Marshal(raw)
}

// ReverseTariffV3ToV2 removes discount_rules.
func ReverseTariffV3ToV2(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal tariff v3: %w", err)
	}
	delete(raw, "discount_rules")
	raw["schema_version"] = 2
	return json.Marshal(raw)
}

// MigrateBillV1ToV2 adds the tariff_snapshot field for historical compatibility.
func MigrateBillV1ToV2(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal bill v1: %w", err)
	}
	if _, ok := raw["tariff_snapshot"]; !ok {
		raw["tariff_snapshot"] = map[string]any{}
	}
	if _, ok := raw["night_overtime_declared"]; !ok {
		raw["night_overtime_declared"] = false
	}
	raw["schema_version"] = 2
	return json.Marshal(raw)
}

// ReverseBillV2ToV1 removes the added fields.
func ReverseBillV2ToV1(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal bill v2: %w", err)
	}
	delete(raw, "tariff_snapshot")
	delete(raw, "night_overtime_declared")
	raw["schema_version"] = 1
	return json.Marshal(raw)
}

// DefaultRegistry returns a registry with all standard migrations pre-registered.
func DefaultRegistry() *Registry {
	r := NewRegistry()
	r.Register(&Migration{From: V1, To: V2, Up: MigrateTariffV1ToV2, Down: ReverseTariffV2ToV1})
	r.Register(&Migration{From: V2, To: V3, Up: MigrateTariffV2ToV3, Down: ReverseTariffV3ToV2})
	return r
}

// BillRegistry returns a registry for bill migrations.
func BillRegistry() *Registry {
	r := NewRegistry()
	r.Register(&Migration{From: V1, To: V2, Up: MigrateBillV1ToV2, Down: ReverseBillV2ToV1})
	return r
}
