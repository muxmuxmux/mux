package finder

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
)

const appleSMSDeliveryPath = "/appleauth/auth/verify/phone"

type appleSMSPermissionKey struct{}

type appleSMSPermission struct {
	phone json.RawMessage
	used  atomic.Bool
}

func appleSMSDeliveryRequest(request *http.Request) bool {
	return request.Method == http.MethodPut && path.Clean(request.URL.Path) == appleSMSDeliveryPath
}

func allowedAppleSMS(request *http.Request) bool {
	permission, _ := request.Context().Value(appleSMSPermissionKey{}).(*appleSMSPermission)
	if permission == nil || permission.used.Load() || request.Context().Err() != nil ||
		!strings.EqualFold(request.URL.Hostname(), "idmsa.apple.com") || request.URL.EscapedPath() != appleSMSDeliveryPath ||
		request.URL.RawQuery != "" || request.URL.ForceQuery || request.GetBody == nil {
		return false
	}
	body, err := request.GetBody()
	if err != nil {
		return false
	}
	defer body.Close()
	const maxDeliveryBody = 4096
	data, err := io.ReadAll(io.LimitReader(body, maxDeliveryBody+1))
	if err != nil || len(data) > maxDeliveryBody {
		return false
	}
	var payload struct {
		Mode        string `json:"mode"`
		PhoneNumber struct {
			ID json.RawMessage `json:"id"`
		} `json:"phoneNumber"`
	}
	return json.Unmarshal(data, &payload) == nil && payload.Mode == "sms" &&
		bytes.Equal(payload.PhoneNumber.ID, permission.phone) && permission.used.CompareAndSwap(false, true)
}
