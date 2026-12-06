package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const legacySMSDevice = "quectel0"
const unknownSMSDevice = "unassigned"

var smsLineID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
var smsLines []smsLine

type smsLine struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// The modem names are defined by chan_quectel; only sections with a serial
// port or modem identity are devices. Keep these names stable across reboots.
func readSMSLines(config io.Reader, firstLabel string) ([]smsLine, error) {
	var lines []smsLine
	seen := make(map[string]bool)
	section := ""
	scanner := bufio.NewScanner(config)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), ";", 2)[0])
		if strings.HasPrefix(line, "[") {
			end := strings.IndexByte(line, ']')
			section = ""
			if end > 1 {
				section = strings.TrimSpace(line[1:end])
			}
			continue
		}
		if section == "" || section == "defaults" || section == "general" || seen[section] {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		switch strings.TrimSpace(key) {
		case "data", "imei", "imsi":
			if !smsLineID.MatchString(section) || section == unknownSMSDevice {
				return nil, fmt.Errorf("invalid SMS modem name %q", section)
			}
			label := section
			if section == legacySMSDevice && firstLabel != "" {
				label = firstLabel
			}
			lines = append(lines, smsLine{ID: section, Label: label})
			seen[section] = true
		}
	}
	return lines, scanner.Err()
}

func loadSMSLines() error {
	file, err := os.Open("/etc/asterisk/quectel.conf")
	if err != nil {
		return err
	}
	defer file.Close()
	smsLines, err = readSMSLines(file, os.Getenv("PHONE_ID"))
	return err
}

func lookupSMSLine(id string) (smsLine, bool) {
	for _, line := range smsLines {
		if line.ID == id {
			return line, true
		}
	}
	return smsLine{}, false
}

func incomingSMSDevice(id string) string {
	if _, ok := lookupSMSLine(id); ok {
		return id
	}
	if id == "" && len(smsLines) == 1 && smsLines[0].ID == legacySMSDevice {
		return legacySMSDevice // Events already queued by the single-card version.
	}
	return unknownSMSDevice
}
