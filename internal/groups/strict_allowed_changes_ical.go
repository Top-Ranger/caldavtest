package groups

import (
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAllowedChangeTarget struct {
	component    string
	recurrenceID string
}

type strictAllowedChangeFrame struct {
	name         string
	recurrenceID string
	start        int
	end          int
}

func strictAllowedChangeLineProperty(line string) (string, string, []string) {
	parts := strictICalSplitUnquoted(line, ':')
	if len(parts) < 2 {
		return "", "", nil
	}
	nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
	name := nameAndParameters[0]
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	return strings.ToUpper(strings.TrimSpace(name)), strings.Join(parts[1:], ":"), nameAndParameters
}

func strictAllowedChangeFrames(lines []string) []strictAllowedChangeFrame {
	var frames []strictAllowedChangeFrame
	var stack []strictAllowedChangeFrame
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "BEGIN:"):
			stack = append(stack, strictAllowedChangeFrame{name: strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):])), start: i, end: -1})
		case strings.HasPrefix(upper, "END:"):
			if len(stack) == 0 {
				continue
			}
			last := len(stack) - 1
			stack[last].end = i
			frames = append(frames, stack[last])
			stack = stack[:last]
		default:
			if len(stack) != 0 {
				name, value, _ := strictAllowedChangeLineProperty(line)
				if name == "RECURRENCE-ID" {
					stack[len(stack)-1].recurrenceID = strings.TrimSpace(value)
				}
			}
		}
	}
	return frames
}

func strictAllowedChangeFindFrame(lines []string, target strictAllowedChangeTarget) (strictAllowedChangeFrame, bool) {
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name == strings.ToUpper(target.component) && frame.recurrenceID == target.recurrenceID {
			return frame, true
		}
	}
	return strictAllowedChangeFrame{}, false
}

func strictAllowedChangeComponentCount(body []byte, target strictAllowedChangeTarget) int {
	count := 0
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name == strings.ToUpper(target.component) && frame.recurrenceID == target.recurrenceID {
			count++
		}
	}
	return count
}

func strictAllowedChangePropertyValues(body []byte, target strictAllowedChangeTarget, wanted string) ([]string, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, target)
	if !found {
		return nil, fmt.Errorf("component %+v not found", target)
	}
	var values []string
	depth := 0
	for i := frame.start + 1; i < frame.end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		name, value, _ := strictAllowedChangeLineProperty(lines[i])
		if name == strings.ToUpper(wanted) {
			values = append(values, value)
		}
	}
	return values, nil
}

func strictAllowedChangeEditProperty(body []byte, target strictAllowedChangeTarget, property, operation, value string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, target)
	if !found {
		return nil, fmt.Errorf("component %+v not found", target)
	}
	var matches []int
	depth := 0
	for i := frame.start + 1; i < frame.end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			depth++
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		name, _, _ := strictAllowedChangeLineProperty(lines[i])
		if name == strings.ToUpper(property) {
			matches = append(matches, i)
		}
	}
	switch operation {
	case "add":
		if len(matches) != 0 {
			return nil, fmt.Errorf("%s already exists in %+v", property, target)
		}
		lines = append(lines, "")
		copy(lines[frame.end+1:], lines[frame.end:])
		lines[frame.end] = property + ":" + value
	case "modify":
		if len(matches) != 1 {
			return nil, fmt.Errorf("%s has %d values in %+v, want one", property, len(matches), target)
		}
		_, _, nameAndParameters := strictAllowedChangeLineProperty(lines[matches[0]])
		lines[matches[0]] = strings.Join(nameAndParameters, ";") + ":" + value
	case "remove":
		if len(matches) != 1 {
			return nil, fmt.Errorf("%s has %d values in %+v, want one", property, len(matches), target)
		}
		lines = append(lines[:matches[0]], lines[matches[0]+1:]...)
	default:
		return nil, fmt.Errorf("unknown property operation %q", operation)
	}
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAllowedChangeExpectProperty(t *harness.T, label string, body []byte, target strictAllowedChangeTarget, property string, want []string) bool {
	values, err := strictAllowedChangePropertyValues(body, target, property)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	gotSorted := append([]string(nil), values...)
	wantSorted := append([]string(nil), want...)
	sort.Strings(gotSorted)
	sort.Strings(wantSorted)
	if strings.Join(gotSorted, "\x00") != strings.Join(wantSorted, "\x00") {
		t.Errorf("%s: %s values in %+v = %q, want %q", label, property, target, values, want)
		return false
	}
	return true
}

func strictAllowedChangeInsertComponent(body []byte, parent, target strictAllowedChangeTarget, componentLines []string) ([]byte, error) {
	if strictAllowedChangeComponentCount(body, target) != 0 {
		return nil, fmt.Errorf("component %+v already exists", target)
	}
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, parent)
	if !found {
		return nil, fmt.Errorf("parent component %+v not found", parent)
	}
	lines = append(lines, make([]string, len(componentLines))...)
	copy(lines[frame.end+len(componentLines):], lines[frame.end:len(lines)-len(componentLines)])
	copy(lines[frame.end:frame.end+len(componentLines)], componentLines)
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAllowedChangeRemoveComponent(body []byte, target strictAllowedChangeTarget) ([]byte, error) {
	if strictAllowedChangeComponentCount(body, target) != 1 {
		return nil, fmt.Errorf("component %+v does not occur exactly once", target)
	}
	lines := ical.Unfold(string(body))
	frame, _ := strictAllowedChangeFindFrame(lines, target)
	lines = append(lines[:frame.start], lines[frame.end+1:]...)
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAllowedChangeExpectComponent(t *harness.T, label string, body []byte, target strictAllowedChangeTarget, want int) bool {
	got := strictAllowedChangeComponentCount(body, target)
	if got != want {
		t.Errorf("%s: component %+v count = %d, want %d", label, target, got, want)
		return false
	}
	return true
}

func strictAllowedChangeRemoveParameter(body []byte, propertyName, address, parameter string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	found := false
	for i, line := range lines {
		name, value, nameAndParameters := strictAllowedChangeLineProperty(line)
		if name != strings.ToUpper(propertyName) || !strings.EqualFold(strings.TrimSpace(value), address) {
			continue
		}
		parameters := nameAndParameters[1:]
		for j, candidate := range parameters {
			candidateName, _, ok := strings.Cut(candidate, "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(candidateName), parameter) {
				continue
			}
			found = true
			parameters = append(parameters[:j], parameters[j+1:]...)
			lines[i] = strings.Join(append([]string{nameAndParameters[0]}, parameters...), ";") + ":" + value
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("parameter %s not found on %s %s", parameter, propertyName, address)
	}
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAllowedChangeExpectParameter(t *harness.T, label string, body []byte, propertyName, address, parameter, want string, wantPresent bool) bool {
	var matched []strictICalProperty
	for _, property := range strictICalProperties(body, propertyName) {
		if strings.EqualFold(property.Value, address) {
			matched = append(matched, property)
		}
	}
	if len(matched) != 1 {
		t.Errorf("%s: %s %s count = %d, want one", label, propertyName, address, len(matched))
		return false
	}
	value, present := matched[0].Parameters[strings.ToUpper(parameter)]
	if present != wantPresent || wantPresent && value != want {
		t.Errorf("%s: %s parameter %s = %q (present %v), want %q (present %v)", label, propertyName, parameter, value, present, want, wantPresent)
		return false
	}
	return true
}

func strictAllowedChangeComponentBody(body []byte, target strictAllowedChangeTarget) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, target)
	if !found {
		return nil, fmt.Errorf("component %+v not found", target)
	}
	return []byte(strings.Join(lines[frame.start:frame.end+1], "\r\n") + "\r\n"), nil
}
