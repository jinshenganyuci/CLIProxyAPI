package config

import (
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// PreserveSessionAffinityDefaultsVersion carries forward the migration marker
// from the previous configuration without applying the migration or changing
// any submitted routing settings. Only the replacement's first document is edited.
func PreserveSessionAffinityDefaultsVersion(previous, replacement []byte) ([]byte, error) {
	path := []string{"routing", "session-affinity-defaults-version"}
	readVersion := func(root *yaml.Node) int {
		node := effectiveConfigValue(root, path...)
		var version int
		if node == nil || node.Decode(&version) != nil {
			return 0
		}
		return version
	}
	// Allow a full replacement to repair a bad file. A successfully decoded
	// first document still supplies the marker even if a later document is bad.
	oldDocs, _ := decodeConfigStream(previous)
	if len(oldDocs) == 0 || len(oldDocs[0].Content) == 0 {
		return replacement, nil
	}
	version := readVersion(oldDocs[0].Content[0])
	if version < sessionAffinityDefaultsVersion {
		return replacement, nil
	}
	docs, err := decodeConfigStream(replacement)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 || len(docs[0].Content) == 0 || docs[0].Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("config must be a mapping")
	}
	root := docs[0].Content[0]
	if readVersion(root) >= version {
		return replacement, nil
	}
	routing := effectiveConfigValue(root, path[0])
	if routing != nil && routing.Kind != yaml.MappingNode && routing.ShortTag() != "!!null" {
		return nil, fmt.Errorf("routing must be a mapping")
	}
	var original *yaml.Node
	if i := directConfigKey(root, path[0]); i >= 0 {
		original = root.Content[i+1]
	}
	setConfigScalar(root, path, strconv.Itoa(version))
	if original != nil {
		routing = root.Content[directConfigKey(root, path[0])+1]
		if routing != original {
			routing.HeadComment, routing.FootComment = original.HeadComment, original.FootComment
		}
	}
	marker := effectiveConfigValue(root, path...)
	marker.Tag, marker.Style = "!!int", 0
	updated, err := encodeConfigDocument(docs[0], replacement, docs)
	if err != nil {
		return nil, err
	}
	checked, err := decodeConfigStream(updated)
	if err != nil {
		return nil, err
	}
	if len(checked) != len(docs) || readVersion(checked[0].Content[0]) != version {
		return nil, fmt.Errorf("could not preserve session affinity migration version")
	}
	return updated, nil
}
