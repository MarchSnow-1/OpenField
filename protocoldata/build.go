// 本文件从已提取的客户端数据目录生成协议数据容器
// 生成逻辑由 cmd/ofextract 在完成提取后调用
//
// This file renders the protocol data container from an already extracted client data directory
// cmd/ofextract calls it once extraction finishes

package protocoldata

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

// protocolTables 是服务端会读取的客户端表文件名清单
// 清单包含字面量 LoadSheet 调用覆盖的表，以及解锁列表与生活职业按变量名加载的十一张表
//
// protocolTables lists the client table files the server reads
// The list covers tables reached through literal LoadSheet calls plus the eleven tables the unlock lists and life professions load by variable name
var protocolTables = []string{
	"Ability", "Abyss", "Achieve", "AchieveQuest", "Action", "Activity", "ActivityGift", "ActivityInvite",
	"ActivityQuest", "ActivityRegular", "ActivitySign", "ActivityTurntable", "ArchaeologyAchieve",
	"Area", "Armor", "BattlePass", "BlessingTree", "BossRush", "Challenge", "Character", "CollectionItem",
	"Cooking", "DailyTask", "Dungeon", "DyeStuff", "Explore", "Expression", "Fashion", "Fishing", "Flag",
	"Gacha", "Gather", "GiftBag", "GlobalConfig", "Handicraft", "Head", "Inscription", "Item",
	"Level", "LifeGather", "Make", "MoonStone", "Pendant", "Pet", "PlayerUnlock", "Poster",
	"Quest", "QuickObtaining", "Reward", "Riddle", "Scene", "Shop", "Spell", "Spin", "Story",
	"TeamGameplay", "Treasure", "TreasureBox", "Umbrella", "Weapon", "Weather",
}

// textSheets 是写入文本段的简体中文子表，只包含服务端展示名称需要的两张
//
// textSheets are the Simplified Chinese sub-tables written into the text section, limited to the two the server needs for display names
var textSheets = []string{"StringItemText", "StringScene"}

// Build 从已提取的客户端数据目录生成协议数据容器字节
// 输入是本项目 ofextract 产出的 data/client 目录，输出是 OFPD 容器
// 清单内的表缺失或描述符无法编译时返回错误，此时不返回容器
//
// Build renders the protocol data container from an already extracted client data directory
// The input is the data/client directory produced by ofextract and the output is an OFPD container
// A missing table in the list or an unbuildable descriptor set fails the call, in which case no container is returned
func Build(clientDataDir string) ([]byte, error) {
	netRaw, err := readRequired(filepath.Join(clientDataDir, "pb", "net_full_descriptor_set.bytes"))
	if err != nil {
		return nil, fmt.Errorf("%w\nHint: run cmd/ofextract to produce the extracted client data directory", err)
	}
	cfgRaw, err := readRequired(filepath.Join(clientDataDir, "pb", "cfg_descriptor_set.bytes"))
	if err != nil {
		return nil, fmt.Errorf("%w\nHint: run cmd/ofextract to produce the extracted client data directory", err)
	}
	files, err := DescriptorFiles(cfgRaw)
	if err != nil {
		return nil, fmt.Errorf("compile cfg descriptors: %w", err)
	}

	tablesPayload, err := buildTables(clientDataDir, files)
	if err != nil {
		return nil, err
	}
	textsPayload, err := buildTexts(clientDataDir, files)
	if err != nil {
		return nil, err
	}
	scenePayload, err := buildSceneAssets(clientDataDir)
	if err != nil {
		return nil, err
	}

	container, err := Encode(ClientDataVersion(clientDataDir), []Section{
		{Name: SectionNetDescriptors, Type: SectionRaw, Payload: netRaw},
		{Name: SectionCfgDescriptors, Type: SectionRaw, Payload: cfgRaw},
		{Name: SectionTables, Type: SectionJSONRows, Payload: tablesPayload},
		{Name: SectionTexts, Type: SectionJSONRows, Payload: textsPayload},
		{Name: SectionSceneAssets, Type: SectionJSONRows, Payload: scenePayload},
	})
	if err != nil {
		return nil, fmt.Errorf("encode container: %w", err)
	}
	// 重新解析刚生成的字节，尽早发现写出端与读取端的格式分歧
	//
	// Parse the bytes just generated to catch a format mismatch between the writer and the reader early
	if _, err := Decode(container); err != nil {
		return nil, fmt.Errorf("verify generated container: %w", err)
	}
	return container, nil
}

// buildTables 把清单中的每张表解码成 JSON 行集，键为 表名.子表名
// 任何一张清单内的表文件缺失都会让本次生成失败，避免产出缺少关键表的容器
//
// buildTables decodes every listed table into JSON row sets keyed by table and sheet name
// A missing table file in the list fails the whole run so a container without a required table is not written
func buildTables(clientDataDir string, files *protoregistry.Files) ([]byte, error) {
	tables := make(map[string][]map[string]any, len(protocolTables))
	var missing []string
	for _, excel := range protocolTables {
		tablePath := filepath.Join(clientDataDir, "tables", excel+".bytes")
		raw, err := os.ReadFile(tablePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				missing = append(missing, excel+".bytes")
				continue
			}
			return nil, fmt.Errorf("read %s: %w", tablePath, err)
		}
		desc, err := files.FindDescriptorByName(protoreflect.FullName("protocol.All" + excel + "Datas"))
		if err != nil {
			return nil, fmt.Errorf("find descriptor protocol.All%sDatas: %w", excel, err)
		}
		md, ok := desc.(protoreflect.MessageDescriptor)
		if !ok {
			return nil, fmt.Errorf("protocol.All%sDatas is not a message descriptor", excel)
		}
		all := dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(raw, all); err != nil {
			return nil, fmt.Errorf("unmarshal %s: %w", tablePath, err)
		}
		fields := md.Fields()
		for i := 0; i < fields.Len(); i++ {
			sheetFd := fields.Get(i)
			if sheetFd.Kind() != protoreflect.MessageKind || sheetFd.IsList() {
				continue
			}
			datasFd := sheetFd.Message().Fields().ByName("datas")
			if datasFd == nil || !datasFd.IsList() {
				continue
			}
			list := all.Get(sheetFd).Message().Get(datasFd).List()
			sheetRows := make([]map[string]any, 0, list.Len())
			for j := 0; j < list.Len(); j++ {
				sheetRows = append(sheetRows, MessageToRow(list.Get(j).Message()))
			}
			tables[excel+"."+string(sheetFd.Name())] = sheetRows
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("client data is missing %d table files: %s\nHint: run cmd/ofextract to produce the extracted client data directory", len(missing), strings.Join(missing, ", "))
	}
	payload, err := json.Marshal(tables)
	if err != nil {
		return nil, fmt.Errorf("marshal tables rows: %w", err)
	}
	return payload, nil
}

// buildTexts 从简体中文字符串表提取服务端展示名称需要的子表
//
// buildTexts extracts the sub-tables needed for server display names from the Simplified Chinese string table
func buildTexts(clientDataDir string, files *protoregistry.Files) ([]byte, error) {
	desc, err := files.FindDescriptorByName("protocol.AllStringDatas")
	if err != nil {
		return nil, fmt.Errorf("find descriptor protocol.AllStringDatas: %w", err)
	}
	md, ok := desc.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, errors.New("protocol.AllStringDatas is not a message descriptor")
	}
	tablePath := filepath.Join(clientDataDir, "tables", "String_Simplified.bytes")
	raw, err := os.ReadFile(tablePath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w\nHint: run cmd/ofextract to produce the extracted client data directory", tablePath, err)
	}
	all := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(raw, all); err != nil {
		return nil, fmt.Errorf("unmarshal %s: %w", tablePath, err)
	}
	texts := make(map[string][]map[string]any, len(textSheets))
	for _, sheet := range textSheets {
		sheetFd := md.Fields().ByName(protoreflect.Name(sheet))
		if sheetFd == nil || sheetFd.Kind() != protoreflect.MessageKind {
			return nil, fmt.Errorf("sheet %s not found in protocol.AllStringDatas", sheet)
		}
		datasFd := sheetFd.Message().Fields().ByName("datas")
		if datasFd == nil || !datasFd.IsList() {
			return nil, fmt.Errorf("datas list not found in protocol.AllStringDatas.%s", sheet)
		}
		list := all.Get(sheetFd).Message().Get(datasFd).List()
		sheetRows := make([]map[string]any, 0, list.Len())
		for j := 0; j < list.Len(); j++ {
			sheetRows = append(sheetRows, MessageToRow(list.Get(j).Message()))
		}
		texts[sheet] = sheetRows
	}
	payload, err := json.Marshal(texts)
	if err != nil {
		return nil, fmt.Errorf("marshal text rows: %w", err)
	}
	return payload, nil
}

// buildSceneAssets 把客户端场景配置转换成场景与副本出生点以及小游戏索引行集
// 转换复用本包的 ParseSceneAsset 与 SceneAssetRows，出生点坐标按 100 倍定点整数保存
//
// buildSceneAssets converts the client scene config into scene and dungeon spawn point rows plus mini game index rows
// The conversion reuses ParseSceneAsset and SceneAssetRows from this package and stores spawn coordinates as fixed-point integers scaled by 100
func buildSceneAssets(clientDataDir string) ([]byte, error) {
	assetPath := filepath.Join(clientDataDir, "config", "ScenesConfigAsset.json")
	raw, err := os.ReadFile(assetPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w\nHint: run cmd/ofextract to produce the extracted client data directory", assetPath, err)
	}
	scenes, minis, err := ParseSceneAsset(raw)
	if err != nil {
		return nil, err
	}
	sceneRows, miniRows := SceneAssetRows(scenes, minis)
	payload, err := json.Marshal(map[string][]map[string]any{
		"SceneConfig": sceneRows,
		"MiniGame":    miniRows,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal scene rows: %w", err)
	}
	return payload, nil
}

// readRequired 读取必需文件并在缺失时给出带文件名的错误
//
// readRequired reads a required file and reports its path when it is missing
func readRequired(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return raw, nil
}
