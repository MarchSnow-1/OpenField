// 本文件实现摄影分享域 2551–2564 协议，负责 WebP 照片上传、检索、详情、互动与染色抄作业
// 染色抄作业把请求携带的照片染色方案写入玩家染色存档，并照常递增照片的抄作业计数
// 照片二进制落盘至 photoDir/<code>.webp，元数据与互动状态以 JSON 持久化到 player_kv(namespace="photo_share"，key="all")
//
// This file implements the photo sharing domain (2551-2564) covering WebP uploads, search, detail, interactions, and dye copying
// Dye copying persists the photo dye scheme carried by the request into the player dye archive and still increments the photo copy counter
// Photo bytes are stored at photoDir/<code>.webp while metadata and interaction state are persisted as JSON in player_kv (namespace="photo_share", key="all")
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"openfield/internal/netx"
	"openfield/internal/protocol"
	"openfield/internal/store"
)

// MaxPhotoBytes 限制单张照片上传的原始字节数
//
// MaxPhotoBytes caps the raw byte size of a single uploaded photo
const MaxPhotoBytes = 8 * 1024 * 1024

// DefaultDailyUploadLimit 限制玩家每日可上传的照片数量
//
// DefaultDailyUploadLimit caps how many photos one player may upload per day
const DefaultDailyUploadLimit = 20

// DefaultUploadMaxNum 表示玩家默认可持有的照片格子上限
//
// DefaultUploadMaxNum is the default number of photo slots available to a player
const DefaultUploadMaxNum = 50

const (
	photoShareNamespace = "photo_share"
	photoShareKey       = "all"
	photoGridGrowth     = 5

	photoAuditSuccess int32 = 1
	photoAuditError   int32 = 2

	photoSearchToday        int32 = 1
	photoSearchTotal        int32 = 2
	photoSearchNew          int32 = 3
	photoSearchText         int32 = 4
	photoSearchTextPage     int32 = 5
	photoSearchMyFavorite   int32 = 6
	photoSearchMyShare      int32 = 7
	photoSearchActivity     int32 = 8
	photoSearchActivityRank int32 = 9

	photoTextText int32 = 1
	photoTextCode int32 = 2
	photoTextUID  int32 = 3

	photoOperateLike           int32 = 1
	photoOperateLikeCancel     int32 = 2
	photoOperateFavorite       int32 = 3
	photoOperateFavoriteCancel int32 = 4
	photoOperateDelete         int32 = 5

	// PhotoWall_Daily_Limit 是客户端配置表中的照片墙每日上传上限键，回退默认值为 20
	//
	// PhotoWall_Daily_Limit is the photo-wall daily upload limit key in client tables, with a fallback default of 20
	globalKeyPhotoWallDailyLimit = "PhotoWall_Daily_Limit"
)

// photoDailyQuota 记录玩家在某个自然日的已上传次数
//
// photoDailyQuota tracks how many uploads a player has used on a calendar day
type photoDailyQuota struct {
	Day   string `json:"day"`
	Count uint32 `json:"count"`
}

// PhotoRecord 保存单张照片的元数据与互动计数，二进制内容单独落盘
//
// PhotoRecord stores metadata and interaction counters for one photo, with binary content on disk
type PhotoRecord struct {
	Code             int64           `json:"code"`
	PlayerID         uint32          `json:"player_id"`
	PlayerName       string          `json:"player_name"`
	Head             uint32          `json:"head"`
	Title            string          `json:"title"`
	Tag1             string          `json:"tag1"`
	Tag2             string          `json:"tag2"`
	Tag3             string          `json:"tag3"`
	UploadTime       int64           `json:"upload_time"`
	LikesTotal       uint32          `json:"likes_total"`
	FavoriteTotal    uint32          `json:"favorite_total"`
	DyeDownloadTotal uint32          `json:"dye_download_total"`
	CameraParam      json.RawMessage `json:"camera_param"`
	CharacterID      uint32          `json:"character_id"`
	OutfitIDs        []uint32        `json:"outfit_ids"`
	Outfits          json.RawMessage `json:"outfits"`
	ActivityID       uint32          `json:"activity_id"`
	Status           int32           `json:"status"`
	FilePath         string          `json:"file_path"`
}

// photoShareState 是摄影分享域持久化到 KV 中的完整状态快照
//
// photoShareState is the full state snapshot persisted to KV for the photo domain
type photoShareState struct {
	Photos       map[int64]*PhotoRecord     `json:"photos"`
	NextCode     int64                      `json:"next_code"`
	DailyUploads map[uint32]photoDailyQuota `json:"daily_uploads"`
	ExtraGrids   map[uint32]uint32          `json:"extra_grids"`
	Likes        map[int64]map[uint32]bool  `json:"likes"`
	Favorites    map[uint32]map[int64]bool  `json:"favorites"`
}

// PhotoShareManager 管理照片记录、磁盘文件与互动关系，并提供 2551–2564 的处理方法
//
// PhotoShareManager owns photo records, disk files, and interaction relations, and serves handlers 2551-2564
type PhotoShareManager struct {
	mu           sync.RWMutex
	store        store.ArchiveKVStore
	photoDir     string
	photos       map[int64]*PhotoRecord
	nextCode     atomic.Int64
	dailyUploads map[uint32]photoDailyQuota
	extraGrids   map[uint32]uint32
	likes        map[int64]map[uint32]bool
	favorites    map[uint32]map[int64]bool
}

// NewPhotoShareManager 创建照片分享管理器并从 KV 加载既有快照，目录为空时使用默认 data/photo
//
// NewPhotoShareManager creates a manager and loads an existing snapshot from KV, falling back to data/photo when dir is empty
func NewPhotoShareManager(st store.ArchiveKVStore, photoDir string) *PhotoShareManager {
	if strings.TrimSpace(photoDir) == "" {
		photoDir = filepath.Join("data", "photo")
	}
	m := &PhotoShareManager{
		store:        st,
		photoDir:     photoDir,
		photos:       make(map[int64]*PhotoRecord),
		dailyUploads: make(map[uint32]photoDailyQuota),
		extraGrids:   make(map[uint32]uint32),
		likes:        make(map[int64]map[uint32]bool),
		favorites:    make(map[uint32]map[int64]bool),
	}
	m.nextCode.Store(time.Now().UnixMilli())
	_ = os.MkdirAll(m.photoDir, 0755)
	m.load()
	return m
}

// load 从 KV 读取持久化快照并重建内存索引，调用方需持有写锁或处于初始化阶段
//
// load reads the persisted snapshot from KV and rebuilds in-memory indexes, with the caller holding the write lock or initializing
func (m *PhotoShareManager) load() {
	if m.store == nil {
		return
	}
	raw, err := m.store.GetArchiveKV(context.Background(), 0, photoShareNamespace, photoShareKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var st photoShareState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return
	}
	if st.Photos != nil {
		m.photos = st.Photos
	}
	if st.DailyUploads != nil {
		m.dailyUploads = st.DailyUploads
	}
	if st.ExtraGrids != nil {
		m.extraGrids = st.ExtraGrids
	}
	if st.Likes != nil {
		m.likes = st.Likes
	}
	if st.Favorites != nil {
		m.favorites = st.Favorites
	}
	maxCode := int64(0)
	for code, rec := range m.photos {
		if rec == nil {
			delete(m.photos, code)
			continue
		}
		if len(rec.CameraParam) == 0 {
			rec.CameraParam = json.RawMessage("{}")
		}
		if len(rec.Outfits) == 0 {
			rec.Outfits = json.RawMessage("[]")
		}
		if rec.OutfitIDs == nil {
			rec.OutfitIDs = []uint32{}
		}
		if code > maxCode {
			maxCode = code
		}
	}
	base := m.nextCode.Load()
	if st.NextCode > base {
		base = st.NextCode
	}
	if maxCode+1 > base {
		base = maxCode + 1
	}
	m.nextCode.Store(base)
}

// save 将当前状态写回 KV，调用方需持有写锁
//
// save writes the current state back to KV, with the caller holding the write lock
func (m *PhotoShareManager) save() {
	if m.store == nil {
		return
	}
	st := photoShareState{
		Photos:       m.photos,
		NextCode:     m.nextCode.Load(),
		DailyUploads: m.dailyUploads,
		ExtraGrids:   m.extraGrids,
		Likes:        m.likes,
		Favorites:    m.favorites,
	}
	if raw, err := json.Marshal(st); err == nil {
		_ = m.store.SetArchiveKV(context.Background(), 0, photoShareNamespace, photoShareKey, string(raw))
	}
}

// photoPath 返回指定照片码对应的磁盘文件路径
//
// photoPath returns the on-disk path for the given photo code
func (m *PhotoShareManager) photoPath(code int64) string {
	return filepath.Join(m.photoDir, fmt.Sprintf("%d.webp", code))
}

// dailyUploadLimit 返回 PhotoWall_Daily_Limit 配置值，配置缺失或非法时退回默认常量
//
// dailyUploadLimit returns the PhotoWall_Daily_Limit value, falling back to the default constant when missing or invalid
func (e *Engine) dailyUploadLimit() uint32 {
	if e == nil || e.tables == nil || len(e.tables.GlobalConfig) == 0 {
		return DefaultDailyUploadLimit
	}
	v := e.tables.GlobalInt(globalKeyPhotoWallDailyLimit, DefaultDailyUploadLimit)
	if v <= 0 {
		return DefaultDailyUploadLimit
	}
	return uint32(v)
}

// remainingUploadLimit 返回玩家今日剩余上传额度，成功与失败的 2556 回包共用该值
// 当日已上传次数达到上限时剩余额度为零，跨日配额自然重置
// remainingUploadLimit returns today's remaining upload quota, shared by both success and failure 2556 replies
// The remainder is zero once today's uploads reach the limit, and the daily quota resets naturally on the next day
func (m *PhotoShareManager) remainingUploadLimit(e *Engine, pid uint32) uint32 {
	limit := e.dailyUploadLimit()
	today := time.Now().Format("2006-01-02")
	used := uint32(0)
	if m != nil {
		m.mu.RLock()
		quota := m.dailyUploads[pid]
		m.mu.RUnlock()
		if quota.Day == today {
			used = quota.Count
		}
	}
	if limit <= used {
		return 0
	}
	return limit - used
}

// uploadMaxNum 返回玩家当前可用的上传格总数，包含通过 2563 扩容的额外格数
// 内部自行加读锁，调用点不得已经持有 m.mu，否则会重复加锁
//
// uploadMaxNum returns the player's total upload slots including extra grids granted through 2563
// It takes the read lock itself, so callers must not already hold m.mu or the lock would be taken twice
func (m *PhotoShareManager) uploadMaxNum(pid uint32) uint32 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.uploadMaxNumLocked(pid)
}

// uploadMaxNumLocked 与 uploadMaxNum 取值一致，供已经持锁的调用点复用
//
// uploadMaxNumLocked returns the same value as uploadMaxNum for callers that already hold m.mu
func (m *PhotoShareManager) uploadMaxNumLocked(pid uint32) uint32 {
	return uint32(DefaultUploadMaxNum) + m.extraGrids[pid]
}

// currentPhotoCharacter 返回当前出战角色编号，未配置时回退到初始角色
//
// currentPhotoCharacter returns the active character ID, falling back to the starter character when unset
func (e *Engine) currentPhotoCharacter(pid uint32) uint32 {
	if e == nil {
		return DefaultStarterCharID
	}
	charID := e.loadTeam(pid).Char1
	if charID == 0 {
		charID = DefaultStarterCharID
	}
	return charID
}

// isWebP 通过 RIFF....WEBP 魔数判断字节切片是否为 WebP 容器
//
// isWebP checks the RIFF....WEBP magic bytes to decide whether a byte slice is a WebP container
func isWebP(b []byte) bool {
	return len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP"
}

func photoAuditName(v int32) string {
	switch v {
	case photoAuditSuccess:
		return "AuditStatus_SUCCESS"
	case photoAuditError:
		return "AuditStatus_ERROR"
	default:
		return "AuditStatus_NONE"
	}
}

func photoReq(e *Engine, pkt netx.Packet) *dynamicpb.Message {
	if e == nil || e.reg == nil {
		return nil
	}
	_, msg, _, err := e.reg.DecodeBody(pkt.Head.MsgID, 0, pkt.Payload)
	if err != nil || msg == nil {
		return nil
	}
	return msg
}

func photoField(msg *dynamicpb.Message, name string) protoreflect.FieldDescriptor {
	if msg == nil {
		return nil
	}
	return msg.Descriptor().Fields().ByName(protoreflect.Name(name))
}

func photoBytesField(msg *dynamicpb.Message, name string) []byte {
	if fd := photoField(msg, name); fd != nil {
		return msg.Get(fd).Bytes()
	}
	return nil
}

func photoStringField(msg *dynamicpb.Message, name string) string {
	if fd := photoField(msg, name); fd != nil {
		return msg.Get(fd).String()
	}
	return ""
}

func photoInt64Field(msg *dynamicpb.Message, name string) int64 {
	if fd := photoField(msg, name); fd != nil {
		return msg.Get(fd).Int()
	}
	return 0
}

func photoUint32Field(msg *dynamicpb.Message, name string) uint32 {
	if fd := photoField(msg, name); fd != nil {
		return uint32(msg.Get(fd).Uint())
	}
	return 0
}

func photoBoolField(msg *dynamicpb.Message, name string) bool {
	if fd := photoField(msg, name); fd != nil {
		return msg.Get(fd).Bool()
	}
	return false
}

func photoEnumField(msg *dynamicpb.Message, name string) int32 {
	if fd := photoField(msg, name); fd != nil {
		return int32(msg.Get(fd).Enum())
	}
	return 0
}

func photoMessageJSON(msg *dynamicpb.Message, name, fallback string) json.RawMessage {
	fd := photoField(msg, name)
	if fd == nil || !msg.Has(fd) {
		return json.RawMessage(fallback)
	}
	nested, ok := msg.Get(fd).Message().(*dynamicpb.Message)
	if !ok || nested == nil {
		return json.RawMessage(fallback)
	}
	raw, err := protocol.MarshalJSON(nested)
	if err != nil {
		return json.RawMessage(fallback)
	}
	return raw
}

// photoNestedMessage 读取指定的嵌套消息字段，字段缺失或类型不符时返回 nil
//
// photoNestedMessage reads the named nested message field and returns nil when it is absent or not a message
func photoNestedMessage(msg *dynamicpb.Message, name string) *dynamicpb.Message {
	fd := photoField(msg, name)
	if fd == nil || !msg.Has(fd) {
		return nil
	}
	nested, ok := msg.Get(fd).Message().(*dynamicpb.Message)
	if !ok {
		return nil
	}
	return nested
}

// photoPosColors 把 PosColor 列表转换为染色颜色列表，非消息元素会被跳过
//
// photoPosColors converts a PosColor list into dye colors and skips elements that are not messages
func photoPosColors(msg *dynamicpb.Message, name string) []DyeRGBColor {
	fd := photoField(msg, name)
	if fd == nil || !fd.IsList() {
		return nil
	}
	list := msg.Get(fd).List()
	colors := make([]DyeRGBColor, 0, list.Len())
	for i := 0; i < list.Len(); i++ {
		item, ok := list.Get(i).Message().(*dynamicpb.Message)
		if !ok {
			continue
		}
		colors = append(colors, DyeRGBColor{
			Pos:   photoUint32Field(item, "pos"),
			Red:   photoUint32Field(item, "red"),
			Green: photoUint32Field(item, "green"),
			Blue:  photoUint32Field(item, "blue"),
		})
	}
	return colors
}

func (m *PhotoShareManager) liked(code int64, pid uint32) bool {
	return m.likes[code] != nil && m.likes[code][pid]
}

func (m *PhotoShareManager) favorited(pid uint32, code int64) bool {
	return m.favorites[pid] != nil && m.favorites[pid][code]
}

func (m *PhotoShareManager) addLike(code int64, pid uint32) {
	if m.likes[code] == nil {
		m.likes[code] = make(map[uint32]bool)
	}
	m.likes[code][pid] = true
}

func (m *PhotoShareManager) removeLike(code int64, pid uint32) bool {
	if m.likes[code] == nil || !m.likes[code][pid] {
		return false
	}
	delete(m.likes[code], pid)
	return true
}

func (m *PhotoShareManager) addFavorite(pid uint32, code int64) {
	if m.favorites[pid] == nil {
		m.favorites[pid] = make(map[int64]bool)
	}
	m.favorites[pid][code] = true
}

func (m *PhotoShareManager) removeFavorite(pid uint32, code int64) bool {
	if m.favorites[pid] == nil || !m.favorites[pid][code] {
		return false
	}
	delete(m.favorites[pid], code)
	return true
}

// detailMap 构造 PhotoDetailInfo 的 JSON 载荷，点赞与收藏状态按当前查看者动态计算
//
// detailMap builds a PhotoDetailInfo JSON payload with like and favorite status resolved for the current viewer
func (m *PhotoShareManager) detailMap(rec *PhotoRecord, viewerPID uint32) map[string]any {
	camera := rec.CameraParam
	if len(camera) == 0 {
		camera = json.RawMessage("{}")
	}
	outfits := rec.Outfits
	if len(outfits) == 0 {
		outfits = json.RawMessage("[]")
	}
	outfitIDs := rec.OutfitIDs
	if outfitIDs == nil {
		outfitIDs = []uint32{}
	}
	return map[string]any{
		"code":               rec.Code,
		"player_label":       rec.PlayerID,
		"player_id":          rec.PlayerID,
		"player_name":        rec.PlayerName,
		"head":               rec.Head,
		"upload_time":        rec.UploadTime,
		"weaponId":           DefaultStarterWeaponID,
		"outfits":            outfits,
		"badge":              uint32(5000),
		"title":              rec.Title,
		"tag1":               rec.Tag1,
		"tag2":               rec.Tag2,
		"likes_total":        rec.LikesTotal,
		"favorite_total":     rec.FavoriteTotal,
		"dye_download_total": rec.DyeDownloadTotal,
		"likes_status":       m.liked(rec.Code, viewerPID),
		"favorite_status":    m.favorited(viewerPID, rec.Code),
		"camera_param":       camera,
		"character_id":       rec.CharacterID,
		"outfit_ids":         outfitIDs,
		"tag3":               rec.Tag3,
		"activity_id":        rec.ActivityID,
		"status":             photoAuditName(rec.Status),
	}
}

// previewMap 构造 PhotoPreviewInfo 的 JSON 载荷
//
// previewMap builds a PhotoPreviewInfo JSON payload
func (m *PhotoShareManager) previewMap(rec *PhotoRecord, viewerPID uint32) map[string]any {
	return map[string]any{
		"code":         rec.Code,
		"player_label": rec.PlayerID,
		"player_id":    rec.PlayerID,
		"player_name":  rec.PlayerName,
		"head":         rec.Head,
		"title":        rec.Title,
		"likes_total":  rec.LikesTotal,
		"likes_status": m.liked(rec.Code, viewerPID),
		"activity_id":  rec.ActivityID,
		"status":       photoAuditName(rec.Status),
	}
}

// photoUploadHead 读取玩家当前头像编号，资料缺失、读取失败或头像为 0 时回退到默认头像 9005
//
// photoUploadHead reads the player's current head ID, falling back to the default 9005 when the profile is missing, unreadable, or the head is 0
func (e *Engine) photoUploadHead(pid uint32) uint32 {
	if e == nil || e.store == nil || pid == 0 {
		return 9005
	}
	profile, err := e.store.GetPlayer(context.Background(), pid)
	if err != nil || profile == nil || profile.Head == 0 {
		return 9005
	}
	return profile.Head
}

// HandleUpload 处理 2551 UploadPhotoShareReq 并返回 2552，校验 WebP 魔数与当日配额后落盘并记录元数据
//
// HandleUpload serves 2551 UploadPhotoShareReq and replies with 2552 after validating WebP magic and the daily quota before persisting bytes and metadata
func (m *PhotoShareManager) HandleUpload(e *Engine, sess *netx.Session, pkt netx.Packet) {
	reply := func(status string, info map[string]any) {
		payload := map[string]any{"status": status}
		if info != nil {
			payload["info"] = info
		}
		_ = sess.SendJSON(2552, pkt.Head.PacketID, payload)
	}
	msg := photoReq(e, pkt)
	if msg == nil {
		reply("StatusCode_BAD_REQ", nil)
		return
	}
	file := photoBytesField(msg, "file")
	if len(file) == 0 {
		reply("StatusCode_BAD_REQ", nil)
		return
	}
	if len(file) > MaxPhotoBytes {
		reply("StatusCode_PS_UPLOAD_LIMIT", nil)
		return
	}
	if !isWebP(file) {
		reply("StatusCode_BAD_REQ", nil)
		return
	}

	pid, name := sess.PlayerInfo()
	today := time.Now().Format("2006-01-02")
	limit := e.dailyUploadLimit()
	m.mu.Lock()
	defer m.mu.Unlock()
	quota := m.dailyUploads[pid]
	if quota.Day != today {
		quota = photoDailyQuota{Day: today}
	}
	if quota.Count >= limit {
		reply("StatusCode_PS_TODAY_UPLOAD_LIMIT", nil)
		return
	}

	code := m.nextCode.Add(1)
	path := m.photoPath(code)
	if err := os.MkdirAll(m.photoDir, 0755); err != nil {
		reply("StatusCode_SYS_ERR", nil)
		return
	}
	if err := os.WriteFile(path, file, 0644); err != nil {
		reply("StatusCode_SYS_ERR", nil)
		return
	}
	activityID := uint32(0)
	if photoBoolField(msg, "is_activity") {
		activityID = 1
	}
	rec := &PhotoRecord{
		Code:        code,
		PlayerID:    pid,
		PlayerName:  name,
		Head:        e.photoUploadHead(pid),
		Title:       photoStringField(msg, "title"),
		Tag1:        photoStringField(msg, "tag1"),
		Tag2:        photoStringField(msg, "tag2"),
		Tag3:        photoStringField(msg, "tag3"),
		UploadTime:  time.Now().Unix(),
		CameraParam: photoMessageJSON(msg, "camera_param", "{}"),
		Outfits:     json.RawMessage("[]"),
		OutfitIDs:   []uint32{},
		CharacterID: e.currentPhotoCharacter(pid),
		ActivityID:  activityID,
		Status:      photoAuditSuccess,
		FilePath:    path,
	}
	m.photos[code] = rec
	quota.Count++
	m.dailyUploads[pid] = quota
	m.save()
	reply("StatusCode_OK", m.detailMap(rec, pid))
}

// HandleChangeTitle 处理 2553 ChangePhotoShareTitleReq 并返回 2554，仅照片作者可以修改标题与标签
//
// HandleChangeTitle serves 2553 ChangePhotoShareTitleReq and replies with 2554, allowing only the author to update title and tags
func (m *PhotoShareManager) HandleChangeTitle(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	msg := photoReq(e, pkt)
	if msg == nil {
		_ = sess.SendJSON(2554, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "title": "", "tag1": "", "tag2": ""})
		return
	}
	code := photoInt64Field(msg, "code")
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.photos[code]
	if rec == nil || rec.PlayerID != pid {
		_ = sess.SendJSON(2554, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "title": "", "tag1": "", "tag2": ""})
		return
	}
	rec.Title = photoStringField(msg, "title")
	rec.Tag1 = photoStringField(msg, "tag1")
	rec.Tag2 = photoStringField(msg, "tag2")
	m.save()
	_ = sess.SendJSON(2554, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"title":  rec.Title,
		"tag1":   rec.Tag1,
		"tag2":   rec.Tag2,
	})
}

func photoSearchBy(textType int32, text string, all []*PhotoRecord) []*PhotoRecord {
	switch textType {
	case photoTextText:
		hits := make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if strings.Contains(rec.Title, text) || strings.Contains(rec.Tag1, text) ||
				strings.Contains(rec.Tag2, text) || strings.Contains(rec.Tag3, text) {
				hits = append(hits, rec)
			}
		}
		return hits
	case photoTextCode:
		code, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return []*PhotoRecord{}
		}
		hits := make([]*PhotoRecord, 0, 1)
		for _, rec := range all {
			if rec.Code == code {
				hits = append(hits, rec)
			}
		}
		return hits
	case photoTextUID:
		uid, err := strconv.ParseUint(text, 10, 32)
		if err != nil {
			return []*PhotoRecord{}
		}
		hits := make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if rec.PlayerID == uint32(uid) {
				hits = append(hits, rec)
			}
		}
		return hits
	default:
		return all
	}
}

// HandleSearch 处理 2555 PhotoShareSearchReq 并返回 2556，覆盖全部检索类型与三段索引分页
//
// HandleSearch serves 2555 PhotoShareSearchReq and replies with 2556, covering all search types and index-based paging
func (m *PhotoShareManager) HandleSearch(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	msg := photoReq(e, pkt)
	if msg == nil {
		// 错误分支与成功分支统一返回今日剩余上传额度，避免客户端在该分支读到上限值
		// The error branch returns today's remaining upload quota just like the success branch, so the client does not read the limit value in that branch
		_ = sess.SendJSON(2556, pkt.Head.PacketID, map[string]any{
			"status":           "StatusCode_BAD_REQ",
			"photos":           []any{},
			"activity_photos":  []any{},
			"totalNum":         uint32(0),
			"endIndex":         uint32(0),
			"todayUploadLimit": m.remainingUploadLimit(e, pid),
			"uploadMaxNum":     m.uploadMaxNum(pid),
		})
		return
	}
	searchType := photoEnumField(msg, "search_type")
	textType := photoEnumField(msg, "text_type")
	text := photoStringField(msg, "text")
	start := int(photoUint32Field(msg, "startIndex"))
	end := int(photoUint32Field(msg, "endIndex"))

	m.mu.RLock()
	defer m.mu.RUnlock()
	all := make([]*PhotoRecord, 0, len(m.photos))
	for _, rec := range m.photos {
		all = append(all, rec)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].UploadTime == all[j].UploadTime {
			return all[i].Code > all[j].Code
		}
		return all[i].UploadTime > all[j].UploadTime
	})

	var hits []*PhotoRecord
	switch searchType {
	case photoSearchToday:
		today := time.Now().Format("2006-01-02")
		hits = make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if time.Unix(rec.UploadTime, 0).Format("2006-01-02") == today {
				hits = append(hits, rec)
			}
		}
	case photoSearchNew:
		hits = all
	case photoSearchTotal:
		hits = append([]*PhotoRecord(nil), all...)
		sort.SliceStable(hits, func(i, j int) bool {
			return hits[i].LikesTotal > hits[j].LikesTotal
		})
	case photoSearchText, photoSearchTextPage:
		hits = photoSearchBy(textType, text, all)
	case photoSearchMyFavorite:
		hits = make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if m.favorited(pid, rec.Code) {
				hits = append(hits, rec)
			}
		}
	case photoSearchMyShare:
		hits = make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if rec.PlayerID == pid {
				hits = append(hits, rec)
			}
		}
	case photoSearchActivity, photoSearchActivityRank:
		hits = make([]*PhotoRecord, 0, len(all))
		for _, rec := range all {
			if rec.ActivityID != 0 {
				hits = append(hits, rec)
			}
		}
		if searchType == photoSearchActivityRank {
			sort.SliceStable(hits, func(i, j int) bool {
				return hits[i].LikesTotal > hits[j].LikesTotal
			})
		}
	default:
		hits = all
	}

	total := len(hits)
	if start > total {
		start = total
	}
	if end == 0 || end > total {
		end = total
	}
	if start > end {
		start = end
	}
	previews := make([]map[string]any, 0, end-start)
	for _, rec := range hits[start:end] {
		previews = append(previews, m.previewMap(rec, pid))
	}
	today := time.Now().Format("2006-01-02")
	usedToday := uint32(0)
	if quota := m.dailyUploads[pid]; quota.Day == today {
		usedToday = quota.Count
	}
	// 成功分支同样返回今日剩余上传额度，与失败分支口径一致
	// The success branch also returns today's remaining upload quota, matching the failure branch semantics
	limit := e.dailyUploadLimit()
	remain := uint32(0)
	if limit > usedToday {
		remain = limit - usedToday
	}
	_ = sess.SendJSON(2556, pkt.Head.PacketID, map[string]any{
		"status":           "StatusCode_OK",
		"photos":           previews,
		"totalNum":         uint32(total),
		"endIndex":         uint32(end),
		"todayUploadLimit": remain,
		"activity_photos":  []any{},
		"uploadMaxNum":     m.uploadMaxNumLocked(pid),
	})
}

// HandleDetail 处理 2557 PhotoShareDetailReq 并返回 2558，违规照片仅作者可见
//
// HandleDetail serves 2557 PhotoShareDetailReq and replies with 2558, hiding rejected photos from non-authors
func (m *PhotoShareManager) HandleDetail(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	msg := photoReq(e, pkt)
	if msg == nil {
		_ = sess.SendJSON(2558, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "info": map[string]any{}})
		return
	}
	code := photoInt64Field(msg, "code")
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec := m.photos[code]
	if rec == nil || (rec.Status == photoAuditError && rec.PlayerID != pid) {
		_ = sess.SendJSON(2558, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST", "info": map[string]any{}})
		return
	}
	_ = sess.SendJSON(2558, pkt.Head.PacketID, map[string]any{
		"status": "StatusCode_OK",
		"info":   m.detailMap(rec, pid),
	})
}

// HandleOperate 处理 2559 OperatePhotoShareReq 并返回 2560，涵盖点赞、收藏、删除与整理
//
// HandleOperate serves 2559 OperatePhotoShareReq and replies with 2560, covering likes, favorites, deletion, and move
func (m *PhotoShareManager) HandleOperate(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	reply := func(status string, code int64) {
		_ = sess.SendJSON(2560, pkt.Head.PacketID, map[string]any{"status": status, "code": code})
	}
	msg := photoReq(e, pkt)
	if msg == nil {
		reply("StatusCode_PS_NOT_EXIST", 0)
		return
	}
	code := photoInt64Field(msg, "code")
	op := photoEnumField(msg, "operate_type")
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.photos[code]
	if rec == nil {
		reply("StatusCode_PS_NOT_EXIST", code)
		return
	}
	switch op {
	case photoOperateLike:
		if m.liked(code, pid) {
			reply("StatusCode_PS_LIKE_FAIL", code)
			return
		}
		m.addLike(code, pid)
		rec.LikesTotal++
	case photoOperateLikeCancel:
		if m.removeLike(code, pid) && rec.LikesTotal > 0 {
			rec.LikesTotal--
		}
	case photoOperateFavorite:
		if !m.favorited(pid, code) {
			m.addFavorite(pid, code)
			rec.FavoriteTotal++
		}
	case photoOperateFavoriteCancel:
		if m.removeFavorite(pid, code) && rec.FavoriteTotal > 0 {
			rec.FavoriteTotal--
		}
	case photoOperateDelete:
		if rec.PlayerID != pid {
			reply("StatusCode_PS_NOT_EXIST", code)
			return
		}
		delete(m.photos, code)
		delete(m.likes, code)
		for owner := range m.favorites {
			delete(m.favorites[owner], code)
		}
		_ = os.Remove(m.photoPath(code))
		m.save()
		reply("StatusCode_OK", code)
		return
	}
	m.save()
	reply("StatusCode_OK", code)
}

// HandleCopyFashionDye 处理 2561 PhotoShareCopyFashionDyeReq 并返回 2562，递增照片抄作业计数并把请求携带的染色方案写入玩家存档
// 请求未携带方案或方案为空时只计数，方案索引越界回 BAD_REQ，照片不存在回 PS_NOT_EXIST
//
// HandleCopyFashionDye serves 2561 PhotoShareCopyFashionDyeReq and replies with 2562, incrementing the photo copy counter and persisting the requested dye scheme into the player archive
// A request without a scheme or with an empty scheme only counts, an out-of-range scheme index replies BAD_REQ, and a missing photo replies PS_NOT_EXIST
func (m *PhotoShareManager) HandleCopyFashionDye(e *Engine, sess *netx.Session, pkt netx.Packet) {
	msg := photoReq(e, pkt)
	if msg == nil {
		_ = sess.SendJSON(2562, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST"})
		return
	}
	pid, _ := sess.PlayerInfo()
	code := photoInt64Field(msg, "code")

	// 先解析并校验照片方案，非法方案在计数前拒绝，避免坏请求留下错误的抄作业计数
	//
	// The photo scheme is parsed and validated first, so a malformed scheme is rejected before counting and cannot leave a wrong copy counter
	var (
		outfitID   uint32
		schemeIdx  uint32
		copiedDye  []DyeRGBColor
		hasDyePlan bool
	)
	if outfit := photoNestedMessage(msg, "outfit"); outfit != nil {
		outfitID = photoUint32Field(outfit, "outfitId")
		if scheme := photoNestedMessage(outfit, "dyeSchemes"); scheme != nil && outfitID != 0 {
			schemeIdx = photoUint32Field(scheme, "schemeIndex")
			copiedDye = photoPosColors(scheme, "colors")
			hasDyePlan = len(copiedDye) > 0
		}
	}
	if hasDyePlan && schemeIdx > e.dyeUnlockConfigFor().maxIndex {
		_ = sess.SendJSON(2562, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ"})
		return
	}

	m.mu.Lock()
	rec := m.photos[code]
	if rec == nil {
		m.mu.Unlock()
		_ = sess.SendJSON(2562, pkt.Head.PacketID, map[string]any{"status": "StatusCode_PS_NOT_EXIST"})
		return
	}
	rec.DyeDownloadTotal++
	m.save()
	m.mu.Unlock()

	// 照片方案来自客户端请求，落库后重登与 1006 重建都会返回抄到的颜色，而不是服务器上一次的随机待保存色
	// 染色存档写入在照片元数据解锁之后进行，避免两把锁交叉持有
	//
	// The photo scheme comes from the client request, and persisting it makes relogin and 1006 rebuild return the copied colors instead of the server's previous random pending color
	// The dye archive write runs after the photo metadata lock is released so the two locks are never held at the same time
	if hasDyePlan && !e.applyCopiedDyeScheme(pid, outfitID, schemeIdx, copiedDye) {
		_ = sess.SendJSON(2562, pkt.Head.PacketID, map[string]any{"status": "StatusCode_BAD_REQ"})
		return
	}
	_ = sess.SendJSON(2562, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

// HandleAddUploadGrid 处理 2563 PhotoSharePaymentAddUploadGridReq 并返回 2564，为玩家增加五个上传格
//
// HandleAddUploadGrid serves 2563 PhotoSharePaymentAddUploadGridReq and replies with 2564, granting five more upload slots to the player
func (m *PhotoShareManager) HandleAddUploadGrid(e *Engine, sess *netx.Session, pkt netx.Packet) {
	pid, _ := sess.PlayerInfo()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.extraGrids[pid] += photoGridGrowth
	m.save()
	_ = sess.SendJSON(2564, pkt.Head.PacketID, map[string]any{"status": "StatusCode_OK"})
}

// ResetDailyQuota 清除玩家当日上传配额，playerID 为 0 时清空全部玩家的配额记录
//
// ResetDailyQuota clears the daily upload quota for one player, or for every player when playerID is 0
func (m *PhotoShareManager) ResetDailyQuota(playerID uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if playerID == 0 {
		m.dailyUploads = make(map[uint32]photoDailyQuota)
	} else {
		delete(m.dailyUploads, playerID)
	}
	m.save()
}

// ResetPhotoQuota 供控制台调用以重置照片墙当日上传配额，未挂载管理器时返回 nil
//
// ResetPhotoQuota is the console-facing entry point for resetting photo-wall daily upload quotas and returns nil when no manager is attached
func (e *Engine) ResetPhotoQuota(playerID uint32) error {
	if e == nil || e.photos == nil {
		return nil
	}
	e.photos.ResetDailyQuota(playerID)
	return nil
}
