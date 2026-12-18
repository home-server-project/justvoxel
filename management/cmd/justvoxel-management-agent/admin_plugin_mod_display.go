package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const modDisplayLimit = 256

var modDisplayVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+~-]*$`)
var modDisplayPlaceholderPattern = regexp.MustCompile(`\$\{|{{|@[A-Za-z0-9_.-]+@`)

func modDisplayText(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(value, ""))
	value = strings.TrimSpace(value)
	if len(value) > modDisplayLimit {
		return ""
	}
	return value
}

func modDescriptorDisplay(raw []byte, loader string) (name, version string) {
	switch loader {
	case "fabric", "quilt":
		fields := modDisplayJSONObject(raw)
		if loader == "quilt" {
			fields = modDisplayJSONObject(fields["quilt_loader"])
		}
		if fields["id"] == nil {
			return "", ""
		}
		metadata := fields
		if loader == "quilt" {
			metadata = modDisplayJSONObject(fields["metadata"])
		}
		name = modDisplayJSONString(metadata["name"])
		version = modDisplayJSONString(fields["version"])
	case "forge", "neoforge":
		name, version = modDisplayTOML(raw)
	}
	name, version = modDisplayText(name), modDisplayText(version)
	if modDisplayPlaceholderPattern.MatchString(name) {
		name = ""
	}
	if !modDisplayVersionPattern.MatchString(version) {
		version = ""
	}
	return name, version
}

func modDisplayJSONString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func modDisplayJSONObject(raw []byte) map[string]json.RawMessage {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil
		}
		key, ok := token.(string)
		var value json.RawMessage
		if !ok || decoder.Decode(&value) != nil {
			return nil
		}
		if _, duplicate := fields[key]; duplicate {
			value = nil
		}
		fields[key] = value
	}
	return fields
}

var modDisplayTOMLTable = regexp.MustCompile(`^\[\[[ \t]*(?:mods|"mods"|'mods')[ \t]*\]\]$`)

const modDisplayTOMLQuoted = `"(?:[^"\\\x00-\x08\x0a-\x1f\x7f]|\\(?:["\\btnfr]|u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8}))*"|'[^'\x00-\x08\x0a-\x1f\x7f]*'`

var modDisplayTOMLLiteral = regexp.MustCompile(`^(` + modDisplayTOMLQuoted + `)[ \t]*(?:#.*)?$`)

const modDisplayTOMLCompositeMember = `(?:[^"'{}\[\]#]|` + modDisplayTOMLQuoted + `)*`

var modDisplayTOMLSingleLineComposite = regexp.MustCompile(`^(?:\[` + modDisplayTOMLCompositeMember + `\]|\{` + modDisplayTOMLCompositeMember + `\})[ \t]*(?:#.*)?$`)

func modDisplayTOML(raw []byte) (name, version string) {
	// Only a single [[mods]] table with a literal modId can describe the JAR
	// unambiguously. File-level and dependency fields have different meanings.
	inMod, seenMod, multiline := false, false, ""
	fields := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if multiline != "" {
			if forgeMultilineClosed(line, multiline) {
				multiline = ""
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			header, _, _ := strings.Cut(line, "#")
			// An escaped table name could be another spelling of mods.
			if strings.Contains(header, "\\") {
				return "", ""
			}
			inMod = modDisplayTOMLTable.MatchString(strings.TrimSpace(header))
			if inMod && seenMod {
				return "", ""
			}
			seenMod = seenMod || inMod
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if strings.HasPrefix(value, "[") || strings.HasPrefix(value, "{") {
			// A multiline string opener can look like adjacent quoted scalars.
			if strings.Contains(value, "\"\"\"") || strings.Contains(value, "'''") || !modDisplayTOMLSingleLineComposite.MatchString(value) {
				return "", ""
			}
		}
		for _, delimiter := range []string{"\"\"\"", "'''"} {
			if strings.HasPrefix(value, delimiter) && !forgeMultilineClosed(value[len(delimiter):], delimiter) {
				multiline = delimiter
			}
		}
		if !inMod {
			continue
		}
		if len(key) >= 2 && (key[0] == '\'' || key[0] == '"') && key[0] == key[len(key)-1] {
			if key[0] == '"' && strings.Contains(key, "\\") {
				return "", ""
			}
			key = key[1 : len(key)-1]
		}
		switch key {
		case "modId", "displayName", "version":
			if _, duplicate := fields[key]; duplicate {
				fields[key] = ""
			} else {
				fields[key] = modDisplayTOMLString(value)
			}
		}
	}
	if id := fields["modId"]; multiline != "" || !modIDPattern.MatchString(id) || strings.Contains(id, "-") {
		return "", ""
	}
	return fields["displayName"], fields["version"]
}

func modDisplayTOMLString(value string) string {
	match := modDisplayTOMLLiteral.FindStringSubmatch(value)
	if match == nil {
		return ""
	}
	literal := match[1]
	if literal[0] == '\'' {
		return literal[1 : len(literal)-1]
	}
	decoded, err := strconv.Unquote(literal)
	if err != nil {
		return ""
	}
	return decoded
}
