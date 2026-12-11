// 本文件对摄影分享域 2551–2564 进行单元测试，覆盖 WebP 魔数校验、落盘、权限、分页、互动与染色计数
// 使用 t.TempDir() 临时目录、net.Pipe() 内存连接与临时 SQLite 库，全部测试数据仅采用 example 通用占位值
//
// This file unit-tests the photo sharing domain (2551-2564) covering WebP magic validation, disk persistence, permissions, paging, interactions, and dye counting
// It uses t.TempDir(), an in-memory net.Pipe() connection, and a temporary SQLite database with generic example fixtures only
package game

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang/snappy"

	"openfield/internal/gamedata"
	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

type photoTestEnv struct {
	mgr     *PhotoShareManager
	engine  *Engine
	client  net.Conn
	readBuf *bufio.Reader
	sess    *netx.Session
	st      store.Store
}

func newPhotoTestEnv(t *testing.T) *photoTestEnv {
	t.Helper()
	reg := sharedClientRegistry(t)
	st, err := store.Open(context.Background(), store.Config{
		Driver: "sqlite",
		DSN:    filepath.Join(t.TempDir(), "example.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = cli.Close() })
	sess := netx.NewSession(1, srv, reg, 0, 5*time.Second)
	go sess.Run(nil)
	t.Cleanup(func() { sess.Close() })
	mgr := NewPhotoShareManager(st, filepath.Join(t.TempDir(), "photo"))
	engine := &Engine{reg: reg, photos: mgr}
	return &photoTestEnv{
		mgr:     mgr,
		engine:  engine,
		client:  cli,
		readBuf: bufio.NewReader(cli),
		sess:    sess,
		st:      st,
	}
}

func photoPacket(env *photoTestEnv, msgID uint32, fields map[string]any) netx.Packet {
	body, err := json.Marshal(fields)
	if err != nil {
		panic(err)
	}
	payload, err := env.engine.reg.EncodeJSON(msgID, body)
	if err != nil {
		panic(err)
	}
	return netx.Packet{Head: protocol.PacketHead{MsgID: msgID}, Payload: payload}
}

// photoResponse 解码指定 MsgID 的响应帧，跳过会话启动阶段可能存在的其他帧
//
// photoResponse decodes the response frame for a given MsgID, skipping unrelated frames from session startup
func photoResponse(t *testing.T, env *photoTestEnv, msgID uint32) map[string]any {
	t.Helper()
	_ = env.client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var lb [2]byte
		if _, err := io.ReadFull(env.readBuf, lb[:]); err != nil {
			t.Fatalf("read headLen waiting for %d: %v", msgID, err)
		}
		n := int(binary.BigEndian.Uint16(lb[:]))
		hb := make([]byte, n)
		if _, err := io.ReadFull(env.readBuf, hb); err != nil {
			t.Fatalf("read head waiting for %d: %v", msgID, err)
		}
		head, err := env.engine.reg.DecodePacketHead(hb)
		if err != nil {
			t.Fatalf("decode head: %v", err)
		}
		body := make([]byte, head.BodyLen)
		if _, err := io.ReadFull(env.readBuf, body); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if head.Flag == 1 {
			body, err = snappy.Decode(nil, body)
			if err != nil {
				t.Fatalf("snappy decode: %v", err)
			}
		}
		if head.MsgID != msgID {
			continue
		}
		_, msg, _, err := env.engine.reg.DecodeBody(head.MsgID, 0, body)
		if err != nil {
			t.Fatalf("decode body %d: %v", head.MsgID, err)
		}
		jb, err := protocol.MarshalJSON(msg)
		if err != nil {
			t.Fatalf("marshal response %d: %v", head.MsgID, err)
		}
		var out map[string]any
		if err := json.Unmarshal(jb, &out); err != nil {
			t.Fatalf("unmarshal response %d: %v", head.MsgID, err)
		}
		return out
	}
}

func sampleWebP(extra string) []byte {
	b := append([]byte("RIFF"), []byte{0x10, 0x00, 0x00, 0x00}...)
	b = append(b, []byte("WEBP")...)
	return append(b, []byte(extra)...)
}

func TestPhotoShareUploadAndValidation(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")

	valid := sampleWebP("example-webp-payload")
	bad := append([]byte("JPEG"), []byte{0x10, 0x00, 0x00, 0x00}...)
	bad = append(bad, []byte("WEBP")...)

	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{"file": []byte("not-webp")}))
	if rsp := photoResponse(t, env, 2552); rsp["status"] != "StatusCode_BAD_REQ" {
		t.Fatalf("expected BAD_REQ for short payload, got %+v", rsp)
	}
	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{"file": bad}))
	if rsp := photoResponse(t, env, 2552); rsp["status"] != "StatusCode_BAD_REQ" {
		t.Fatalf("expected BAD_REQ for bad magic, got %+v", rsp)
	}
	if len(env.mgr.photos) != 0 {
		t.Fatalf("invalid uploads must not create records, got %d", len(env.mgr.photos))
	}

	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
		"file": valid, "title": "example", "tag1": "example", "tag2": "example", "tag3": "example",
	}))
	rsp := photoResponse(t, env, 2552)
	if rsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected OK upload, got %+v", rsp)
	}
	if len(env.mgr.photos) != 1 {
		t.Fatalf("expected one stored photo, got %d", len(env.mgr.photos))
	}
	var code int64
	for c, rec := range env.mgr.photos {
		code = c
		if rec.Title != "example" || rec.Status != photoAuditSuccess || rec.PlayerID != 1001 {
			t.Fatalf("unexpected record: %+v", rec)
		}
	}
	got, err := os.ReadFile(env.mgr.photoPath(code))
	if err != nil {
		t.Fatalf("read stored webp: %v", err)
	}
	if !bytes.Equal(got, valid) {
		t.Fatalf("disk bytes mismatch: got %d bytes, want %d", len(got), len(valid))
	}

	// 重启后从 KV 恢复元数据
	//
	// Restore metadata from KV after a simulated restart
	reloaded := NewPhotoShareManager(env.mgr.store, env.mgr.photoDir)
	if reloaded.photos[code] == nil || reloaded.photos[code].Title != "example" {
		t.Fatal("photo metadata not restored after reload")
	}
	if reloaded.nextCode.Load() <= code {
		t.Fatal("next code must advance past restored records")
	}
}

func TestPhotoShareChangeTitlePermission(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
		"file": sampleWebP("example"), "title": "example",
	}))
	_ = photoResponse(t, env, 2552)
	var code int64
	for c := range env.mgr.photos {
		code = c
	}

	env.mgr.HandleChangeTitle(env.engine, env.sess, photoPacket(env, 2553, map[string]any{
		"code": code, "title": "ExampleTitle", "tag1": "example", "tag2": "example",
	}))
	if rsp := photoResponse(t, env, 2554); rsp["status"] != "StatusCode_OK" || rsp["title"] != "ExampleTitle" {
		t.Fatalf("author title change failed: %+v", rsp)
	}
	if env.mgr.photos[code].Title != "ExampleTitle" {
		t.Fatalf("author title change not applied: %+v", env.mgr.photos[code])
	}

	// 作者身份校验在响应前完成，辅助会话无需读取响应帧
	//
	// Author checks finish before a response is sent, so the helper session need not read a frame
	otherSrv, otherCli := net.Pipe()
	defer otherCli.Close()
	other := netx.NewSession(2, otherSrv, env.engine.reg, 0, time.Second)
	go other.Run(nil)
	defer other.Close()
	other.BindPlayer(2002, "example")
	env.mgr.HandleChangeTitle(env.engine, other, photoPacket(env, 2553, map[string]any{"code": code, "title": "Hacked"}))
	if env.mgr.photos[code].Title != "ExampleTitle" {
		t.Fatal("non-author must not change photo title")
	}
}

func TestPhotoShareSearchPaging(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	for i := 0; i < 3; i++ {
		env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
			"file": sampleWebP("example"), "title": "example", "tag1": "example",
		}))
		_ = photoResponse(t, env, 2552)
	}
	env.mgr.mu.Lock()
	for code, rec := range env.mgr.photos {
		rec.UploadTime = 1000 + code
	}
	env.mgr.mu.Unlock()

	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{
		"search_type": "PhotoSearchType_TOTAL", "startIndex": 0, "endIndex": 2,
	}))
	rsp := photoResponse(t, env, 2556)
	if rsp["status"] != "StatusCode_OK" || rsp["totalNum"] != float64(3) {
		t.Fatalf("unexpected search response: %+v", rsp)
	}
	photos, _ := rsp["photos"].([]any)
	if len(photos) != 2 {
		t.Fatalf("expected page of 2 photos, got %d", len(photos))
	}
	for _, p := range photos {
		m := p.(map[string]any)
		if m["status"] != "AuditStatus_SUCCESS" {
			t.Fatalf("unexpected preview entry: %+v", m)
		}
		// protojson 默认省略 false 字段，未点赞时 likes_status 可能不出现在 JSON 中
		//
		// protojson omits false fields by default, so likes_status may be absent when it is false
		if v, ok := m["likes_status"]; ok && v != false {
			t.Fatalf("unexpected likes_status in preview: %+v", m)
		}
	}

	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{
		"search_type": "PhotoSearchType_MY_SHARE", "startIndex": 1, "endIndex": 3,
	}))
	rsp = photoResponse(t, env, 2556)
	photos, _ = rsp["photos"].([]any)
	if len(photos) != 2 {
		t.Fatalf("expected my-share page of 2 photos, got %d", len(photos))
	}
}

func TestPhotoShareOperateAndDye(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
		"file": sampleWebP("example"), "title": "example",
	}))
	_ = photoResponse(t, env, 2552)
	var code int64
	for c := range env.mgr.photos {
		code = c
	}

	env.mgr.HandleOperate(env.engine, env.sess, photoPacket(env, 2559, map[string]any{
		"code": code, "operate_type": "PhotoOperateType_LIKE",
	}))
	if rsp := photoResponse(t, env, 2560); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("like failed: %+v", rsp)
	}
	if env.mgr.photos[code].LikesTotal != 1 || !env.mgr.liked(code, 1001) {
		t.Fatalf("like not applied: %+v", env.mgr.photos[code])
	}
	env.mgr.HandleOperate(env.engine, env.sess, photoPacket(env, 2559, map[string]any{
		"code": code, "operate_type": "PhotoOperateType_FAVORITE",
	}))
	if rsp := photoResponse(t, env, 2560); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("favorite failed: %+v", rsp)
	}
	if env.mgr.photos[code].FavoriteTotal != 1 || !env.mgr.favorited(1001, code) {
		t.Fatalf("favorite not applied: %+v", env.mgr.photos[code])
	}

	env.mgr.HandleDetail(env.engine, env.sess, photoPacket(env, 2557, map[string]any{"code": code}))
	detailRsp := photoResponse(t, env, 2558)
	info, _ := detailRsp["info"].(map[string]any)
	if info["likes_status"] != true || info["favorite_status"] != true {
		t.Fatalf("detail interaction statuses wrong: %+v", detailRsp)
	}

	for i := 0; i < 2; i++ {
		env.mgr.HandleCopyFashionDye(env.engine, env.sess, photoPacket(env, 2561, map[string]any{"code": code}))
		if rsp := photoResponse(t, env, 2562); len(rsp) != 1 || rsp["status"] != "StatusCode_OK" {
			t.Fatalf("2562 must carry status only, got %+v", rsp)
		}
	}
	if env.mgr.photos[code].DyeDownloadTotal != 2 {
		t.Fatal("dye copy counter must increment per request")
	}

	env.mgr.HandleOperate(env.engine, env.sess, photoPacket(env, 2559, map[string]any{
		"code": code, "operate_type": "PhotoOperateType_DEL",
	}))
	if rsp := photoResponse(t, env, 2560); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("delete failed: %+v", rsp)
	}
	if len(env.mgr.photos) != 0 {
		t.Fatal("photo must be deleted")
	}
	if _, err := os.Stat(env.mgr.photoPath(code)); !os.IsNotExist(err) {
		t.Fatalf("disk file must be removed, got err=%v", err)
	}

	env.sess.BindPlayer(2002, "example")
	env.mgr.HandleAddUploadGrid(env.engine, env.sess, photoPacket(env, 2563, map[string]any{}))
	if rsp := photoResponse(t, env, 2564); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("add grid failed: %+v", rsp)
	}
	if env.mgr.extraGrids[2002] != photoGridGrowth {
		t.Fatalf("extra grids not added: %v", env.mgr.extraGrids)
	}
}

func TestPhotoShareDailyLimitAndReset(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.engine.tables = gamedata.Empty()
	env.engine.tables.GlobalConfig[globalKeyPhotoWallDailyLimit] = "2"

	// 上传前查询应显示配置中的完整剩余次数
	//
	// The search before upload should show the full configured remaining quota
	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{
		"search_type": "PhotoSearchType_TOTAL", "startIndex": 0, "endIndex": 10,
	}))
	if rsp := photoResponse(t, env, 2556); rsp["todayUploadLimit"] != float64(2) {
		t.Fatalf("expected full configured quota, got %+v", rsp)
	}

	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
		"file": sampleWebP("example"), "title": "example",
	}))
	if rsp := photoResponse(t, env, 2552); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("upload failed: %+v", rsp)
	}

	// 上传一张后剩余次数减 1
	//
	// Remaining quota drops by one after a single upload
	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{
		"search_type": "PhotoSearchType_TOTAL", "startIndex": 0, "endIndex": 10,
	}))
	if rsp := photoResponse(t, env, 2556); rsp["todayUploadLimit"] != float64(1) {
		t.Fatalf("expected remaining quota to drop by one, got %+v", rsp)
	}

	// 重置后恢复满额
	//
	// Reset restores the full quota
	if err := env.engine.ResetPhotoQuota(1001); err != nil {
		t.Fatalf("ResetPhotoQuota: %v", err)
	}
	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{
		"search_type": "PhotoSearchType_TOTAL", "startIndex": 0, "endIndex": 10,
	}))
	if rsp := photoResponse(t, env, 2556); rsp["todayUploadLimit"] != float64(2) {
		t.Fatalf("expected restored quota after reset, got %+v", rsp)
	}

	// playerID 为 0 时清空全部玩家配额
	//
	// A zero playerID clears quotas for every player
	env.mgr.mu.Lock()
	env.mgr.dailyUploads[2002] = photoDailyQuota{Day: "example", Count: 1}
	env.mgr.mu.Unlock()
	env.mgr.ResetDailyQuota(0)
	env.mgr.mu.RLock()
	cleared := len(env.mgr.dailyUploads) == 0
	env.mgr.mu.RUnlock()
	if !cleared {
		t.Fatal("ResetDailyQuota(0) must clear all players")
	}
}

func TestPhotoShareWebPRawStorage(t *testing.T) {
	t.Parallel()
	raw := sampleWebP("example-webp-payload")

	// 上传路径必须原样落盘客户端 WebP 字节，避免 HTTP 拉图再次翻转
	//
	// The upload path must persist client WebP bytes unchanged so HTTP delivery does not flip them again
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.engine.tables = gamedata.Empty()
	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{"file": raw, "title": "example"}))
	if rsp := photoResponse(t, env, 2552); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("upload of real webp failed: %+v", rsp)
	}
	var code int64
	for c, rec := range env.mgr.photos {
		code = c
		if rec.CharacterID != DefaultStarterCharID {
			t.Fatalf("unexpected character id: %d", rec.CharacterID)
		}
	}
	stored, err := os.ReadFile(env.mgr.photoPath(code))
	if err != nil {
		t.Fatalf("read stored webp: %v", err)
	}
	if !bytes.Equal(stored, raw) {
		t.Fatalf("stored bytes must match raw upload, got %d vs %d", len(stored), len(raw))
	}

	env.mgr.HandleDetail(env.engine, env.sess, photoPacket(env, 2557, map[string]any{"code": code}))
	info, _ := photoResponse(t, env, 2558)["info"].(map[string]any)
	if info["weaponId"] != float64(DefaultStarterWeaponID) || info["badge"] != float64(5000) {
		t.Fatalf("unexpected detail weapon/badge defaults: %+v", info)
	}
}

// TestPhotoSearchTodayUploadLimitConsistency 验证 2556 成功与失败分支返回相同的今日剩余上传额度
//
// TestPhotoSearchTodayUploadLimitConsistency verifies that both 2556 success and failure branches return the same remaining daily upload quota
func TestPhotoSearchTodayUploadLimitConsistency(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.engine.tables = gamedata.Empty()

	// 今日已上传两次，额度应反映剩余值而非上限值
	// Two photos were uploaded today, so the quota must report the remainder rather than the limit
	env.mgr.mu.Lock()
	env.mgr.dailyUploads[1001] = photoDailyQuota{Day: time.Now().Format("2006-01-02"), Count: 2}
	env.mgr.mu.Unlock()
	want := env.mgr.remainingUploadLimit(env.engine, 1001)
	if want != DefaultDailyUploadLimit-2 {
		t.Fatalf("remaining quota = %d want %d", want, DefaultDailyUploadLimit-2)
	}

	// 错误分支由无法解码的请求触发，成功分支由正常检索触发
	// The failure branch is triggered by an undecodable request and the success branch by a normal search
	badPayload := netx.Packet{Head: protocol.PacketHead{MsgID: 2555}, Payload: []byte{0xff, 0xff, 0xff}}
	env.mgr.HandleSearch(env.engine, env.sess, badPayload)
	failRsp := photoResponse(t, env, 2556)
	if failRsp["status"] != "StatusCode_BAD_REQ" {
		t.Fatalf("expected BAD_REQ search branch, got %+v", failRsp)
	}
	if got := uint32(failRsp["todayUploadLimit"].(float64)); got != want {
		t.Fatalf("failure branch todayUploadLimit = %d want %d: %+v", got, want, failRsp)
	}

	env.mgr.HandleSearch(env.engine, env.sess, photoPacket(env, 2555, map[string]any{"search_type": "PhotoSearchType_TOTAL"}))
	okRsp := photoResponse(t, env, 2556)
	if okRsp["status"] != "StatusCode_OK" {
		t.Fatalf("expected OK search branch, got %+v", okRsp)
	}
	if got := uint32(okRsp["todayUploadLimit"].(float64)); got != want {
		t.Fatalf("success branch todayUploadLimit = %d want %d: %+v", got, want, okRsp)
	}
}

// TestPhotoShareUploadUsesPlayerHead 验证上传照片使用玩家当前头像，头像为 0 时回退到默认头像 9005
//
// TestPhotoShareUploadUsesPlayerHead verifies uploads carry the player's current head and fall back to the default 9005 when the head is 0
func TestPhotoShareUploadUsesPlayerHead(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		head     uint32
		wantHead uint32
	}{
		{"custom head", 12345, 12345},
		{"zero head fallback", 0, 9005},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newPhotoTestEnv(t)
			env.sess.BindPlayer(1001, "example")
			env.engine.store = env.st

			profile := env.engine.loadOrCreateProfile(1001, "example")
			profile.Head = tc.head
			if err := env.engine.store.SavePlayer(context.Background(), profile); err != nil {
				t.Fatalf("save profile: %v", err)
			}

			env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
				"file": sampleWebP("example"), "title": "example",
			}))
			rsp := photoResponse(t, env, 2552)
			if rsp["status"] != "StatusCode_OK" {
				t.Fatalf("expected OK upload, got %+v", rsp)
			}
			info, _ := rsp["info"].(map[string]any)
			if got := uint32(info["head"].(float64)); got != tc.wantHead {
				t.Fatalf("upload response head = %d, want %d", got, tc.wantHead)
			}
			if len(env.mgr.photos) != 1 {
				t.Fatalf("expected one stored photo, got %d", len(env.mgr.photos))
			}
			for _, rec := range env.mgr.photos {
				if rec.Head != tc.wantHead {
					t.Fatalf("stored record head = %d, want %d", rec.Head, tc.wantHead)
				}
			}
		})
	}
}

// TestPhotoShareCopyFashionDyePersistsScheme 验证 2561 携带的照片染色方案写入玩家存档，越界方案索引回 BAD_REQ 且不计数
//
// TestPhotoShareCopyFashionDyePersistsScheme verifies the photo dye scheme carried by 2561 lands in the player archive, and an out-of-range scheme index replies BAD_REQ without counting
func TestPhotoShareCopyFashionDyePersistsScheme(t *testing.T) {
	t.Parallel()
	env := newPhotoTestEnv(t)
	env.sess.BindPlayer(1001, "example")
	env.engine.store = env.st

	env.mgr.HandleUpload(env.engine, env.sess, photoPacket(env, 2551, map[string]any{
		"file": sampleWebP("example"), "title": "example",
	}))
	_ = photoResponse(t, env, 2552)
	var code int64
	for c := range env.mgr.photos {
		code = c
	}

	env.mgr.HandleCopyFashionDye(env.engine, env.sess, photoPacket(env, 2561, map[string]any{
		"code": code,
		"outfit": map[string]any{
			"outfitId": 5001,
			"dyeSchemes": map[string]any{
				"schemeIndex": 0,
				"colors": []map[string]any{
					{"pos": 0, "red": 10, "green": 20, "blue": 30},
					{"pos": 1, "red": 40, "green": 50, "blue": 60},
				},
			},
		},
	}))
	if rsp := photoResponse(t, env, 2562); rsp["status"] != "StatusCode_OK" {
		t.Fatalf("copy dye status = %+v, want OK", rsp)
	}
	st := env.engine.loadDyeState(1001)
	colors := st.Schemes[5001][0]
	if len(colors) != 2 || colors[0].Pos != 0 || colors[0].Red != 10 || colors[0].Green != 20 || colors[0].Blue != 30 {
		t.Fatalf("copied scheme colors = %+v", colors)
	}
	if colors[1].Pos != 1 || colors[1].Red != 40 || colors[1].Green != 50 || colors[1].Blue != 60 {
		t.Fatalf("copied scheme second color = %+v", colors[1])
	}
	if got := env.mgr.photos[code].DyeDownloadTotal; got != 1 {
		t.Fatalf("dye copy counter = %d, want 1", got)
	}

	env.mgr.HandleCopyFashionDye(env.engine, env.sess, photoPacket(env, 2561, map[string]any{
		"code": code,
		"outfit": map[string]any{
			"outfitId": 5001,
			"dyeSchemes": map[string]any{
				"schemeIndex": 99,
				"colors":      []map[string]any{{"pos": 0, "red": 1, "green": 2, "blue": 3}},
			},
		},
	}))
	if rsp := photoResponse(t, env, 2562); rsp["status"] != "StatusCode_BAD_REQ" {
		t.Fatalf("out-of-range scheme status = %+v, want BAD_REQ", rsp)
	}
	if got := env.mgr.photos[code].DyeDownloadTotal; got != 1 {
		t.Fatalf("rejected copy must not count, counter = %d", got)
	}
}
