package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backend/internal/currentuser"
	"backend/internal/middleware"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handler test ไม่แตะฐานข้อมูล ใช้ mock service แล้วดูว่าด่านกันสิทธิ์ทำงานไหม
// called = service ถูกเรียกหรือยัง (ถ้าด่านกันได้จริง ต้องไม่ถึง service)
type mockService struct {
	Service
	called bool
}

func (m *mockService) ListRooms(context.Context, *currentuser.CurrentUser, ListRoomsQuery) ([]RoomResponse, error) {
	m.called = true
	return []RoomResponse{{ID: room1ID, RoomName: "ห้อง 1", BranchID: openBranchID, IsActive: true}}, nil
}

func (m *mockService) CreateRoom(_ context.Context, req CreateRoomRequest) (RoomResponse, error) {
	m.called = true
	return RoomResponse{ID: "new-room", RoomName: req.RoomName, BranchID: req.BranchID, IsActive: true}, nil
}

func (m *mockService) UpdateRoom(_ context.Context, id string, _ UpdateRoomRequest) (RoomResponse, error) {
	m.called = true
	return RoomResponse{ID: id}, nil
}

func newApp(svc Service, auth fiber.Handler) *fiber.App {
	app := fiber.New()
	NewHandler(svc).registerRoutes(app.Group("/api"), auth)
	return app
}

// fakeAuth ใส่ผู้ใช้ลง context แทน session
func fakeAuth(user *currentuser.CurrentUser) fiber.Handler {
	return func(c fiber.Ctx) error {
		currentuser.Set(c, user)
		return c.Next()
	}
}

func jsonRequest(method, url, body string) *http.Request {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

// writeRequests = เส้นทางที่ admin เท่านั้นเรียกได้
func writeRequests() map[string]func() *http.Request {
	return map[string]func() *http.Request{
		"POST": func() *http.Request {
			return jsonRequest(http.MethodPost, "/api/rooms", `{"branch_id":"`+openBranchID+`","room_name":"ห้อง 9"}`)
		},
		"PATCH": func() *http.Request {
			return jsonRequest(http.MethodPatch, "/api/rooms/"+room1ID, `{"is_active":false}`)
		},
	}
}

var (
	ownBranch   = openBranchID
	branchUser  = &currentuser.CurrentUser{ID: "u1", Role: "branch", BranchID: &ownBranch}
	adminUser   = &currentuser.CurrentUser{ID: "a1", Role: "admin"}
	allRequests = func() map[string]func() *http.Request {
		reqs := writeRequests()
		reqs["GET"] = func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/rooms", nil) }
		return reqs
	}
)

// บัญชีสาขาเพิ่ม / แก้ห้องไม่ได้ → 403 และไม่ถึง service
func TestRoomRoutes_BranchCannotWrite(t *testing.T) {
	for name, req := range writeRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			resp, err := newApp(svc, fakeAuth(branchUser)).Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusForbidden, resp.StatusCode)
			assert.False(t, svc.called, "ด่าน admin ต้องกันก่อนถึง service")
		})
	}
}

// ยังไม่ล็อกอิน (AuthMiddleware ตัวจริง ไม่มี session) → 401 ทุกเส้นทาง และไม่ถึง service
func TestRoomRoutes_NoSessionUnauthorized(t *testing.T) {
	for name, req := range allRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			resp, err := newApp(svc, middleware.AuthMiddleware).Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			assert.False(t, svc.called)
		})
	}
}

// บัญชีสาขาดูรายชื่อห้องได้ (ช่องเลือกห้องตอนจองคิว)
func TestRoomRoutes_BranchCanList(t *testing.T) {
	svc := &mockService{}
	resp, err := newApp(svc, fakeAuth(branchUser)).Test(httptest.NewRequest(http.MethodGet, "/api/rooms", nil))
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, svc.called)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var parsed struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed))
	require.Len(t, parsed.Data, 1)
	assert.Equal(t, "ห้อง 1", parsed.Data[0]["room_name"])
	assert.Equal(t, true, parsed.Data[0]["is_active"])
}

func TestRoomRoutes_AdminCanWrite(t *testing.T) {
	want := map[string]int{"POST": http.StatusCreated, "PATCH": http.StatusOK}
	for name, req := range writeRequests() {
		t.Run(name, func(t *testing.T) {
			svc := &mockService{}
			resp, err := newApp(svc, fakeAuth(adminUser)).Test(req())
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, want[name], resp.StatusCode)
			assert.True(t, svc.called)
		})
	}
}

// body ว่าง / ไม่ใช่ JSON → 400 ก่อนถึง service
func TestRoomRoutes_AdminBadBody(t *testing.T) {
	for _, body := range []string{"", "{}", "not json"} {
		t.Run("body="+body, func(t *testing.T) {
			svc := &mockService{}
			resp, err := newApp(svc, fakeAuth(adminUser)).Test(jsonRequest(http.MethodPost, "/api/rooms", body))
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
			assert.False(t, svc.called)
		})
	}
}

// service จริง + repository ปลอม: error ของ service กลายเป็นรหัส HTTP ที่ถูกต้อง
func TestRoomRoutes_ServiceErrorsMapToStatus(t *testing.T) {
	cases := []struct {
		name string
		req  func() *http.Request
		want int
	}{
		{"duplicate name", func() *http.Request {
			return jsonRequest(http.MethodPost, "/api/rooms", `{"branch_id":"`+openBranchID+`","room_name":"ห้อง 1"}`)
		}, http.StatusConflict},
		{"missing branch", func() *http.Request {
			return jsonRequest(http.MethodPost, "/api/rooms", `{"branch_id":"`+missingID+`","room_name":"ห้อง 9"}`)
		}, http.StatusBadRequest},
		{"room not found", func() *http.Request {
			return jsonRequest(http.MethodPatch, "/api/rooms/"+missingID, `{"room_name":"x"}`)
		}, http.StatusNotFound},
		{"wrong type", func() *http.Request {
			return jsonRequest(http.MethodPatch, "/api/rooms/"+room1ID, `{"is_active":"no"}`)
		}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _ := newService()
			resp, err := newApp(svc, fakeAuth(adminUser)).Test(c.req())
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, c.want, resp.StatusCode)
		})
	}
}
