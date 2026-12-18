package main

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Hub-side validation for add_destination: only the documented Backuply
// destination fields may cross to the agent, with bounded values and no control
// characters. Credentials are accepted here but never stored in audit/logs.

var (
	hubDestNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,99}$`)
	hubDestPathRe = regexp.MustCompile(`^/[A-Za-z0-9_./-]{0,200}$`)
	hubAuthCodeRe = regexp.MustCompile(`^[A-Za-z0-9._!*+/=~-]{8,4096}$`)
	hubDestKeys   = map[string]bool{
		"name": true, "type": true, "hostname": true, "port": true, "auth_type": true,
		"username": true, "password": true, "ssh_key": true, "ssh_key_pass": true,
		"aws_endpoint": true, "aws_region": true, "aws_bucketname": true,
		"aws_accessKey": true, "aws_secretKey": true, "backup_location": true,
		"disk_limit_percent": true, "custom_disk_limit_percent": true,
	}
)

func sanitizeDestinationSpec(in map[string]any) (map[string]any, error) {
	if len(in) == 0 {
		return nil, errors.New("destination is required for add_destination")
	}
	out := map[string]any{}
	for k, v := range in {
		if !hubDestKeys[k] {
			return nil, errors.New("destination field " + strconv.Quote(k) + " is not allowed")
		}
		switch t := v.(type) {
		case string:
			s := strings.TrimSpace(t)
			if len(s) > 8192 || strings.ContainsAny(s, "\x00\r\n") {
				return nil, errors.New("destination field " + strconv.Quote(k) + " is invalid")
			}
			out[k] = s
		case float64:
			out[k] = strconv.FormatInt(int64(t), 10)
		case int:
			out[k] = strconv.Itoa(t)
		case bool:
			if t {
				out[k] = "1"
			}
		case nil:
		default:
			return nil, errors.New("destination field " + strconv.Quote(k) + " has an unsupported type")
		}
	}
	name, _ := out["name"].(string)
	if !hubDestNameRe.MatchString(name) {
		return nil, errors.New("destination name is invalid")
	}
	typ, _ := out["type"].(string)
	switch typ {
	case "ssh", "sftp", "ftp", "softaws", "dropbox", "gdrive", "onedrive":
	default:
		return nil, errors.New("destination type is not supported")
	}
	loc, _ := out["backup_location"].(string)
	if !hubDestPathRe.MatchString(loc) || strings.Contains(loc, "..") {
		return nil, errors.New("backup_location must be an absolute path without '..'")
	}
	if p, ok := out["disk_limit_percent"].(string); ok && p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 100 {
			return nil, errors.New("disk_limit_percent must be 1-100")
		}
	}
	return out, nil
}
