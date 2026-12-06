package main

import "fmt"

func ensureEventColumns() error {
	for _, table := range []string{"sms_log", "call_log"} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name='event_id'", table).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := db.Exec("ALTER TABLE " + table + " ADD COLUMN event_id VARCHAR(128) UNIQUE"); err != nil {
				return err
			}
		}
	}
	return nil
}

func eventID(value string) (any, error) {
	if value == "" {
		return nil, nil
	}
	if len(value) > 128 {
		return nil, fmt.Errorf("event identifier too long")
	}
	return value, nil
}

func insertIncomingSMS(req SMSReciveRequest) (bool, error) {
	id, err := eventID(req.SMSID)
	if err != nil {
		return false, err
	}
	r, err := db.Exec("INSERT INTO sms_log (direction,from_number,to_number,body,status,phone_id,event_id,device) VALUES ('incoming',?,'unknown',?,'received',?,?,?) ON DUPLICATE KEY UPDATE event_id=VALUES(event_id)", req.Number, req.Text, req.PhoneID, id, incomingSMSDevice(req.Device))
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

func insertIncomingCall(req CallRequest) (bool, error) {
	id, err := eventID(req.EventID)
	if err != nil {
		return false, err
	}
	r, err := db.Exec("INSERT INTO call_log (call_type,phone_number,contact_name,duration_seconds,call_time,phone_id,source,event_id) VALUES (?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE event_id=VALUES(event_id)", req.Type, req.Number, req.Name, req.Duration, req.Time, req.PhoneID, req.Source, id)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}
