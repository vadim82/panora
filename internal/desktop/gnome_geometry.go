package desktop

import (
	"context"
	"encoding/json"
	"fmt"
)

func gnomeGeometry(ctx context.Context) (Geometry, error) {
	const displayConfig = "org.gnome.Mutter.DisplayConfig"
	output, err := runBackendCommandWithLimit(ctx, 256<<10, "busctl", "--user", "--auto-start=no", "--json=short",
		"call", displayConfig, "/org/gnome/Mutter/DisplayConfig", displayConfig, "GetCurrentState")
	if err != nil {
		return Geometry{}, err
	}
	return parseGNOMEGeometry([]byte(output))
}

func parseGNOMEGeometry(data []byte) (Geometry, error) {
	var reply struct {
		Type string            `json:"type"`
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return Geometry{}, fmt.Errorf("decode Mutter display state: %w", err)
	}
	if reply.Type != "ua((ssss)a(siiddada{sv})a{sv})a(iiduba(ssss)a{sv})a{sv}" || len(reply.Data) != 4 {
		return Geometry{}, fmt.Errorf("unexpected Mutter display state signature")
	}
	var monitors, logical []json.RawMessage
	if err := json.Unmarshal(reply.Data[1], &monitors); err != nil {
		return Geometry{}, fmt.Errorf("decode Mutter monitors: %w", err)
	}
	if err := json.Unmarshal(reply.Data[2], &logical); err != nil {
		return Geometry{}, fmt.Errorf("decode Mutter logical monitors: %w", err)
	}
	current := make(map[[4]string]DisplayGeometry, len(monitors))
	for _, raw := range monitors {
		var spec [4]string
		var modes []json.RawMessage
		if err := decodeMutterTuple(raw, &spec, &modes, nil); err != nil {
			return Geometry{}, fmt.Errorf("decode Mutter monitor: %w", err)
		}
		for _, rawMode := range modes {
			var width, height int
			var properties map[string]struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if err := decodeMutterTuple(rawMode, nil, &width, &height, nil, nil, nil, &properties); err != nil {
				return Geometry{}, fmt.Errorf("decode Mutter display mode: %w", err)
			}
			if active := properties["is-current"]; active.Type == "b" && string(active.Data) == "true" {
				if _, found := current[spec]; found {
					return Geometry{}, fmt.Errorf("Mutter reported multiple current modes for a display")
				}
				current[spec] = DisplayGeometry{Name: spec[0], Width: width, Height: height}
			}
		}
	}
	// Active physical outputs are the connectors referenced by the logical
	// layout. Count each mirrored output separately for Match monitor.
	displays := []DisplayGeometry{}
	for _, raw := range logical {
		var scale float64
		var transform int
		var specs [][4]string
		if err := decodeMutterTuple(raw, nil, nil, &scale, &transform, nil, &specs, nil); err != nil {
			return Geometry{}, fmt.Errorf("decode Mutter logical monitor: %w", err)
		}
		for _, spec := range specs {
			display, ok := current[spec]
			if !ok {
				return Geometry{}, fmt.Errorf("Mutter reported an active display without a current mode")
			}
			display.Scale = scale
			display.Transform = transform
			displays = append(displays, display)
		}
	}
	return activeDisplayGeometry(displays)
}

// D-Bus structs arrive as positional JSON arrays. A nil destination skips an
// unused field without making a dependency on how busctl encodes its value.
func decodeMutterTuple(raw json.RawMessage, fields ...any) error {
	var tuple []json.RawMessage
	if err := json.Unmarshal(raw, &tuple); err != nil {
		return err
	}
	if len(tuple) != len(fields) {
		return fmt.Errorf("unexpected tuple size %d", len(tuple))
	}
	for index, field := range fields {
		if field != nil {
			if err := json.Unmarshal(tuple[index], field); err != nil {
				return fmt.Errorf("decode field %d: %w", index, err)
			}
		}
	}
	return nil
}
