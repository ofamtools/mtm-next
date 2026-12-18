package webproto

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

var validLayers = []string{"L0", "L1", "L2", "L3", "L4"}

type elementNode struct {
	id          string
	parentID    string
	layer       string
	kind        string
	label       string
	description string
	properties  map[string]any
	propTypes   map[string]string
	behaviors   []BehaviorSpec
}

func newElementNode(spec ElementSpec) *elementNode {
	return &elementNode{
		id:          strings.TrimSpace(spec.ID),
		parentID:    strings.TrimSpace(spec.ParentID),
		layer:       normalizeLayer(spec.Layer),
		kind:        strings.TrimSpace(spec.Kind),
		label:       strings.TrimSpace(spec.Label),
		description: strings.TrimSpace(spec.Description),
		properties:  cloneAnyMap(spec.Properties),
		propTypes:   cloneStringMap(spec.PropTypes),
		behaviors:   cloneBehaviors(spec.Behaviors),
	}
}

func (n *elementNode) nodeID() string { return n.id }

func (n *elementNode) parent() string { return n.parentID }

func (n *elementNode) layerName() string { return n.layer }

func (n *elementNode) snapshot() ElementSpec {
	return ElementSpec{
		ID:          n.id,
		ParentID:    n.parentID,
		Layer:       n.layer,
		Kind:        n.kind,
		Label:       n.label,
		Description: n.description,
		Properties:  cloneAnyMap(n.properties),
		PropTypes:   cloneStringMap(n.propTypes),
		Behaviors:   cloneBehaviors(n.behaviors),
	}
}

func (n *elementNode) applyPatch(patch ElementPatch) error {
	if patch.Layer != nil {
		layer := normalizeLayer(*patch.Layer)
		if !slices.Contains(validLayers, layer) {
			return fmt.Errorf("%w: invalid layer %q", ErrInvalidInput, *patch.Layer)
		}
		n.layer = layer
	}
	if patch.ParentID != nil {
		n.parentID = strings.TrimSpace(*patch.ParentID)
	}
	if patch.Kind != nil {
		kind := strings.TrimSpace(*patch.Kind)
		if kind == "" {
			return fmt.Errorf("%w: element kind cannot be empty", ErrInvalidInput)
		}
		n.kind = kind
	}
	if patch.Label != nil {
		label := strings.TrimSpace(*patch.Label)
		if label == "" {
			return fmt.Errorf("%w: element label cannot be empty", ErrInvalidInput)
		}
		n.label = label
	}
	if patch.Description != nil {
		n.description = strings.TrimSpace(*patch.Description)
	}
	if patch.Properties != nil {
		n.properties = cloneAnyMap(patch.Properties)
	}
	if patch.PropTypes != nil {
		n.propTypes = cloneStringMap(patch.PropTypes)
	}
	if patch.Behaviors != nil {
		n.behaviors = cloneBehaviors(*patch.Behaviors)
	}
	return nil
}

type specStore struct {
	mu        sync.RWMutex
	loaded    bool
	version   int
	updatedAt string
	specPath  string
	order     []string
	nodes     map[string]*elementNode
}

func newSpecStore(specPath string) *specStore {
	return &specStore{
		version:   1,
		updatedAt: nowUTC(),
		specPath:  strings.TrimSpace(specPath),
	}
}

func (s *specStore) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.loadPersisted() {
		return
	}
	s.seedDefaultsLocked()
}

func (s *specStore) snapshot() SpecSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	return s.snapshotLocked()
}

func (s *specStore) updateElement(id string, patch ElementPatch) (SpecSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()

	node, ok := s.nodes[strings.TrimSpace(id)]
	if !ok {
		return SpecSnapshot{}, fmt.Errorf("%w: element %q", ErrNotFound, id)
	}
	if patch.ParentID != nil {
		targetParent := strings.TrimSpace(*patch.ParentID)
		if targetParent == node.nodeID() {
			return SpecSnapshot{}, fmt.Errorf("%w: element cannot be its own parent", ErrInvalidInput)
		}
		if targetParent != "" {
			if _, exists := s.nodes[targetParent]; !exists {
				return SpecSnapshot{}, fmt.Errorf("%w: parent %q", ErrNotFound, targetParent)
			}
		}
	}
	if err := node.applyPatch(patch); err != nil {
		return SpecSnapshot{}, err
	}
	s.version++
	s.updatedAt = nowUTC()
	snap := s.snapshotLocked()
	if err := s.persistLocked(snap); err != nil {
		return SpecSnapshot{}, err
	}
	return snap, nil
}

func (s *specStore) addElement(parentID string, spec ElementSpec) (SpecSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()

	if strings.TrimSpace(parentID) != "" {
		spec.ParentID = strings.TrimSpace(parentID)
	}
	spec.ID = strings.TrimSpace(spec.ID)
	if spec.ID == "" {
		return SpecSnapshot{}, fmt.Errorf("%w: element id is required", ErrInvalidInput)
	}
	if _, exists := s.nodes[spec.ID]; exists {
		return SpecSnapshot{}, fmt.Errorf("%w: element %q already exists", ErrInvalidInput, spec.ID)
	}
	spec.Label = strings.TrimSpace(spec.Label)
	if spec.Label == "" {
		return SpecSnapshot{}, fmt.Errorf("%w: element label is required", ErrInvalidInput)
	}
	spec.Kind = strings.TrimSpace(spec.Kind)
	if spec.Kind == "" {
		spec.Kind = "component"
	}
	spec.Layer = normalizeLayer(spec.Layer)
	if !slices.Contains(validLayers, spec.Layer) {
		return SpecSnapshot{}, fmt.Errorf("%w: invalid layer %q", ErrInvalidInput, spec.Layer)
	}
	if spec.ParentID != "" {
		if _, exists := s.nodes[spec.ParentID]; !exists {
			return SpecSnapshot{}, fmt.Errorf("%w: parent %q", ErrNotFound, spec.ParentID)
		}
	}

	node := newElementNode(spec)
	s.nodes[node.nodeID()] = node
	s.order = append(s.order, node.nodeID())
	s.version++
	s.updatedAt = nowUTC()
	snap := s.snapshotLocked()
	if err := s.persistLocked(snap); err != nil {
		return SpecSnapshot{}, err
	}
	return snap, nil
}

func (s *specStore) removeElement(id string) (SpecSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()

	target := strings.TrimSpace(id)
	if _, ok := s.nodes[target]; !ok {
		return SpecSnapshot{}, fmt.Errorf("%w: element %q", ErrNotFound, target)
	}
	removeSet := map[string]bool{target: true}
	changed := true
	for changed {
		changed = false
		for nodeID, node := range s.nodes {
			if !removeSet[nodeID] && removeSet[node.parent()] {
				removeSet[nodeID] = true
				changed = true
			}
		}
	}
	for nodeID := range removeSet {
		delete(s.nodes, nodeID)
	}
	kept := make([]string, 0, len(s.order))
	for _, nodeID := range s.order {
		if !removeSet[nodeID] {
			kept = append(kept, nodeID)
		}
	}
	s.order = kept
	s.version++
	s.updatedAt = nowUTC()
	snap := s.snapshotLocked()
	if err := s.persistLocked(snap); err != nil {
		return SpecSnapshot{}, err
	}
	return snap, nil
}

func (s *specStore) reset() (SpecSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = true

	s.seedDefaultsLocked()
	s.version++
	s.updatedAt = nowUTC()
	snap := s.snapshotLocked()
	if err := s.persistLocked(snap); err != nil {
		return SpecSnapshot{}, err
	}
	return snap, nil
}

func (s *specStore) seedDefaultsLocked() {
	s.nodes = make(map[string]*elementNode)
	s.order = nil
	for _, spec := range defaultElementSpecs() {
		node := newElementNode(spec)
		s.nodes[node.nodeID()] = node
		s.order = append(s.order, node.nodeID())
	}
}

func (s *specStore) snapshotLocked() SpecSnapshot {
	elements := make([]ElementSpec, 0, len(s.order))
	for _, id := range s.order {
		if node, ok := s.nodes[id]; ok {
			elements = append(elements, node.snapshot())
		}
	}
	return SpecSnapshot{
		Version:   s.version,
		UpdatedAt: s.updatedAt,
		Elements:  elements,
	}
}

func (s *specStore) loadPersisted() bool {
	if s.specPath == "" {
		return false
	}
	raw, err := os.ReadFile(s.specPath)
	if err != nil {
		return false
	}
	var snap SpecSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || len(snap.Elements) == 0 {
		return false
	}
	s.nodes = make(map[string]*elementNode, len(snap.Elements))
	s.order = make([]string, 0, len(snap.Elements))
	for _, spec := range snap.Elements {
		node := newElementNode(spec)
		if node.nodeID() == "" {
			continue
		}
		if _, dup := s.nodes[node.nodeID()]; dup {
			continue
		}
		s.nodes[node.nodeID()] = node
		s.order = append(s.order, node.nodeID())
	}
	if len(s.order) == 0 {
		return false
	}
	if snap.Version > 0 {
		s.version = snap.Version
	}
	if strings.TrimSpace(snap.UpdatedAt) != "" {
		s.updatedAt = snap.UpdatedAt
	}
	return true
}

func (s *specStore) persistLocked(snap SpecSnapshot) error {
	if s.specPath == "" {
		return nil
	}
	dir := filepath.Dir(s.specPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmp := s.specPath + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.specPath)
}

func normalizeLayer(layer string) string {
	return strings.ToUpper(strings.TrimSpace(layer))
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func cloneAnyMap(src map[string]any) map[string]any {
	if len(src) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneAnyValue(v)
	}
	return out
}

func cloneAnyValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return cloneAnyMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = cloneAnyValue(item)
		}
		return out
	default:
		return v
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		trimmedKey := strings.TrimSpace(k)
		trimmedVal := strings.TrimSpace(v)
		if trimmedKey != "" && trimmedVal != "" {
			out[trimmedKey] = trimmedVal
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneBehaviors(src []BehaviorSpec) []BehaviorSpec {
	if len(src) == 0 {
		return []BehaviorSpec{}
	}
	out := make([]BehaviorSpec, len(src))
	for i, b := range src {
		copied := BehaviorSpec{
			ID:          b.ID,
			Label:       strings.TrimSpace(b.Label),
			Trigger:     b.Trigger,
			ControlFlow: slices.Clone(b.ControlFlow),
		}
		if copied.ControlFlow == nil {
			copied.ControlFlow = []FlowStep{}
		}
		if b.APICall != nil {
			copied.APICall = &APICallSpec{
				Method:          b.APICall.Method,
				Path:            b.APICall.Path,
				PayloadTemplate: cloneAnyMap(b.APICall.PayloadTemplate),
			}
		}
		out[i] = copied
	}
	return out
}
