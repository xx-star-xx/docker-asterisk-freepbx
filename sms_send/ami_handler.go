package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

var smsDevicePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
var smsNumberPattern = regexp.MustCompile(`^\+?[0-9]{3,20}$`)

func validateSMSInput(device, recipient, message string) error {
	if !smsDevicePattern.MatchString(device) || !smsNumberPattern.MatchString(recipient) {
		return fmt.Errorf("invalid device or recipient")
	}
	if message == "" || len(message) > 16384 {
		return fmt.Errorf("message must contain 1–16384 bytes")
	}
	for _, r := range message {
		if r == 0 || (r < 32 && r != '\n' && r != '\r' && r != '\t') || r == 127 {
			return fmt.Errorf("unsupported control character in message")
		}
	}
	return nil
}

// The driver accepts C-escaped text. Keep AMI headers on one physical line.
func escapeAMIMessage(message string) string {
	return strings.NewReplacer("\\", "\\\\", "\r", "\\r", "\n", "\\n", "\t", "\\t").Replace(message)
}

func writeAMIAction(w io.Writer, fields [][2]string) error {
	var b strings.Builder
	for _, field := range fields {
		if strings.ContainsAny(field[0]+field[1], "\r\n\x00") {
			return fmt.Errorf("invalid AMI header")
		}
		fmt.Fprintf(&b, "%s: %s\r\n", field[0], field[1])
	}
	b.WriteString("\r\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func readAMIResponse(r *bufio.Reader, actionID string) (map[string]string, error) {
	for {
		response := make(map[string]string)
		total := 0
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return nil, err
			}
			total += len(line)
			if total > 65536 {
				return nil, fmt.Errorf("AMI response too large")
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			key, value, ok := strings.Cut(line, ":")
			if ok {
				response[key] = strings.TrimSpace(value)
			}
		}
		if response["ActionID"] == actionID && response["Response"] != "" {
			return response, nil
		}
	}
}

// SendSMS uses the structured AMI action, never a shell or CLI command.
func SendSMS(config *AMIConfig, device, recipient, message string) (string, error) {
	if err := validateSMSInput(device, recipient, message); err != nil {
		return "", err
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(config.Host, config.Port), 3*time.Second)
	if err != nil {
		return "", fmt.Errorf("AMI connection failed: %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	if banner, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(banner, "Asterisk Call Manager/") {
		return "", fmt.Errorf("invalid AMI greeting")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(random[:])
	if err := writeAMIAction(conn, [][2]string{{"Action", "Login"}, {"ActionID", id}, {"Username", config.Username}, {"Secret", config.Secret}, {"Events", "off"}}); err != nil {
		return "", err
	}
	response, err := readAMIResponse(r, id)
	if err != nil || response["Response"] != "Success" {
		return "", fmt.Errorf("AMI authentication failed")
	}
	id += "-sms"
	if err := writeAMIAction(conn, [][2]string{{"Action", "QuectelSendSMS"}, {"ActionID", id}, {"Device", device}, {"Number", recipient}, {"Message", escapeAMIMessage(message)}, {"Validity", "1440"}, {"Report", "yes"}, {"Payload", id}}); err != nil {
		return "", err
	}
	response, err = readAMIResponse(r, id)
	if err != nil {
		return "", fmt.Errorf("AMI response failed: %w", err)
	}
	if response["Response"] != "Success" {
		return "", fmt.Errorf("modem rejected SMS: %s", response["Message"])
	}
	return response["Message"], nil
}
