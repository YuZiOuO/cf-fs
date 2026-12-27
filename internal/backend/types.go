package backend

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Account struct {
	ID, Name string
}

type Instance struct {
	ID, Tag, URL, Username, Password, Status, Color, WorkerID, Version string
	Mounts                                                             []Mount
	Domains                                                            []Domain
}

type Mount struct {
	ID, Path, Kind, Name, Bucket, Endpoint, AccessKeyID, AccessKeySecret, Region string
}

type Domain struct {
	Hostname     string
	Certificates []Certificate
}

type Certificate struct {
	ID, ExpiresOn string
}

type File struct {
	ID, InstanceID, Path string
	Dir                  bool
	Size                 int64
	Modified             time.Time
}

type Share struct {
	Paths []string
	Exp   time.Time
}

type Transfer struct {
	ID, Name, Direction, Status, Speed, Group string
	Progress                                  int
	Indeterminate, CanPause                   bool
}

var ErrUnauthorized = errors.New("unauthorized")

// APIError is a structured error returned by the sidecar RPC API.
type APIError struct {
	Status  int
	Code    string
	Message string
	Defined bool
}

var fsErrorLabels = map[string]string{
	"ENOENT":    "Not found",
	"EACCES":    "Permission denied",
	"EEXIST":    "Already exists",
	"ENOTDIR":   "Not a directory",
	"EISDIR":    "Is a directory",
	"ENOTEMPTY": "Directory not empty",
	"EXDEV":     "Cross-device operation not permitted",
	"EBUSY":     "Resource busy",
	"EINVAL":    "Invalid argument",
	"EIO":       "I/O error",
}

func (e *APIError) Error() string {
	if e == nil {
		return "API error"
	}
	message := strings.TrimSpace(e.Message)
	if label, ok := fsErrorLabels[strings.ToUpper(e.Code)]; ok {
		if message != "" {
			return label + ": " + message
		}
		return label
	}
	if message != "" {
		return message
	}
	if e.Code != "" {
		return strings.ReplaceAll(strings.ToLower(e.Code), "_", " ")
	}
	if text := http.StatusText(e.Status); text != "" {
		return text
	}
	return fmt.Sprintf("API error (%d)", e.Status)
}

func (e *APIError) Is(target error) bool {
	return e != nil && target == ErrUnauthorized && (e.Status == http.StatusUnauthorized || strings.EqualFold(e.Code, "UNAUTHORIZED"))
}
