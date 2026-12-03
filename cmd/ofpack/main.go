// 本文件实现中立打包器 ofpack，把使用者自备的描述符与行集 JSON 组装成 OFPD 容器
// 它只理解容器分段格式，不识别任何具体游戏的目录结构、表名或资源路径
//
// This file implements the neutral ofpack packer, which assembles caller-provided descriptors and row JSON into an OFPD container
// It understands only the container sections and recognizes no game-specific directory layout, table name or asset path
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openfield/protocoldata"
)

func main() {
	descriptors := flag.String("descriptors", "", "Path to a network FileDescriptorSet file (required)")
	cfgDescriptors := flag.String("cfg-descriptors", "", "Optional path to a config FileDescriptorSet file")
	rowsDir := flag.String("rows", "", "Optional directory whose JSON files become row-set sections, file name without extension is the section name")
	texts := flag.String("texts", "", "Optional JSON file holding a name to row-array object for the texts section")
	sceneAssets := flag.String("scene-assets", "", "Optional JSON file holding a name to row-array object for the scene assets section")
	sourceVersion := flag.String("source-version", "", "Version string recorded as the data source (required)")
	producerVersion := flag.String("producer-version", "", "Version string recorded as the producing tool, defaults to unknown")
	out := flag.String("out", "", "Path of the OFPD container to write (required)")
	flag.Parse()

	if *descriptors == "" || *sourceVersion == "" || *out == "" {
		flag.Usage()
		log.Fatal("missing required flag: -descriptors, -source-version and -out must all be provided")
	}

	netRaw, err := os.ReadFile(*descriptors)
	if err != nil {
		log.Fatalf("read descriptors: %v", err)
	}
	sections := []protocoldata.Section{
		{Name: protocoldata.SectionNetDescriptors, Type: protocoldata.SectionRaw, Payload: netRaw},
	}

	if *cfgDescriptors != "" {
		raw, err := os.ReadFile(*cfgDescriptors)
		if err != nil {
			log.Fatalf("read config descriptors: %v", err)
		}
		sections = append(sections, protocoldata.Section{Name: protocoldata.SectionCfgDescriptors, Type: protocoldata.SectionRaw, Payload: raw})
	}

	if *rowsDir != "" {
		payload, err := collectRowsDir(*rowsDir)
		if err != nil {
			log.Fatalf("collect rows: %v", err)
		}
		sections = append(sections, protocoldata.Section{Name: protocoldata.SectionTables, Type: protocoldata.SectionJSONRows, Payload: payload})
	}

	for _, item := range []struct {
		path    string
		section string
	}{{*texts, protocoldata.SectionTexts}, {*sceneAssets, protocoldata.SectionSceneAssets}} {
		if item.path == "" {
			continue
		}
		raw, err := os.ReadFile(item.path)
		if err != nil {
			log.Fatalf("read %s: %v", item.section, err)
		}
		if !json.Valid(raw) {
			log.Fatalf("read %s: %s is not valid JSON", item.section, item.path)
		}
		sections = append(sections, protocoldata.Section{Name: item.section, Type: protocoldata.SectionJSONRows, Payload: raw})
	}

	producer := *producerVersion
	if producer == "" {
		producer = "unknown"
	}
	container, err := protocoldata.EncodeWithProducer(*sourceVersion, producer, sections)
	if err != nil {
		log.Fatalf("encode container: %v", err)
	}
	if dir := filepath.Dir(*out); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("create output directory: %v", err)
		}
	}
	if err := os.WriteFile(*out, container, 0o644); err != nil {
		log.Fatalf("write container: %v", err)
	}
	log.Printf("wrote %s with %d sections", *out, len(sections))
}

// collectRowsDir 把目录内每个 JSON 文件读成名字到行数组的对象，文件名去掉扩展名就是段内的名字
// 文件内容必须是行数组，否则报错而不是静默跳过
//
// collectRowsDir reads every JSON file in the directory into one name-to-rows object, using the file name without its extension as the name
// Each file must hold a row array, otherwise it fails instead of silently skipping the file
func collectRowsDir(dir string) ([]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]map[string]any, len(entries))
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		var rows []map[string]any
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&rows); err != nil {
			return nil, fmt.Errorf("parse %s as a row array: %w", name, err)
		}
		key := strings.TrimSuffix(name, filepath.Ext(name))
		out[key] = rows
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no .json files found under %s", dir)
	}
	return json.Marshal(out)
}
