package executor

import (
	"fmt"
	"log"
	"strings"

	remoteexecution "github.com/bazelbuild/remote-apis/build/bazel/remote/execution/v2"
)

// ExecutorType represents the type of executor
type ExecutorType string

const (
	ExecutorTypeDirect    ExecutorType = "direct"
	ExecutorTypeDockerNix ExecutorType = "docker-nix"
)

// ExecutorFactory handles the creation of executors based on platform requirements
type ExecutorFactory struct {
	defaultExecutorType ExecutorType
}

// NewExecutorFactory creates a new ExecutorFactory with the specified default executor type
func NewExecutorFactory(defaultType ExecutorType) *ExecutorFactory {
	return &ExecutorFactory{
		defaultExecutorType: defaultType,
	}
}

// CreateExecutor creates an appropriate executor based on platform properties
func (f *ExecutorFactory) CreateExecutor(platform *remoteexecution.Platform) (Executor, error) {
	executorType := f.determineExecutorType(platform)

	log.Printf("🏗️ Creating executor: %s", executorType)

	switch executorType {
	case ExecutorTypeDirect:
		return NewDirectExecutor()
	case ExecutorTypeDockerNix:
		return NewDockerNixExecutor()
	default:
		return nil, fmt.Errorf("unsupported executor type: %s", executorType)
	}
}

// determineExecutorType determines which executor to use based on platform properties
func (f *ExecutorFactory) determineExecutorType(platform *remoteexecution.Platform) ExecutorType {
	if platform == nil {
		log.Printf("🔧 No platform specified, using default executor: %s", f.defaultExecutorType)
		return f.defaultExecutorType
	}

	// Platform propertiesから execution-strategy を探す
	for _, property := range platform.Properties {
		if property.Name == "execution-strategy" {
			strategy := strings.ToLower(strings.TrimSpace(property.Value))
			log.Printf("🎯 Found execution-strategy: %s", strategy)

			switch strategy {
			case "direct":
				return ExecutorTypeDirect
			case "docker-nix":
				return ExecutorTypeDockerNix
			default:
				log.Printf("⚠️ Unknown execution-strategy '%s', using default: %s", strategy, f.defaultExecutorType)
				return f.defaultExecutorType
			}
		}
	}

	// execution-strategy が見つからない場合は他のプロパティから推測
	executorType := f.inferExecutorTypeFromProperties(platform)
	if executorType != "" {
		return executorType
	}

	log.Printf("🔧 No execution-strategy found, using default executor: %s", f.defaultExecutorType)
	return f.defaultExecutorType
}

// inferExecutorTypeFromProperties tries to infer executor type from other platform properties
func (f *ExecutorFactory) inferExecutorTypeFromProperties(platform *remoteexecution.Platform) ExecutorType {
	hasContainerImage := false

	for _, property := range platform.Properties {
		switch property.Name {
		case "container-image":
			if property.Value != "" {
				hasContainerImage = true
				log.Printf("🐳 Found container-image property, suggesting docker-nix executor")
			}
		case "OSFamily":
			log.Printf("🖥️ OSFamily: %s", property.Value)
		}
	}

	// container-image が指定されている場合は docker-nix を推奨
	if hasContainerImage {
		return ExecutorTypeDockerNix
	}

	return ""
}

// GetSupportedExecutorTypes returns a list of supported executor types
func (f *ExecutorFactory) GetSupportedExecutorTypes() []ExecutorType {
	return []ExecutorType{ExecutorTypeDirect, ExecutorTypeDockerNix}
}

// ValidateExecutorType checks if the given executor type is supported
func (f *ExecutorFactory) ValidateExecutorType(executorType ExecutorType) bool {
	supportedTypes := f.GetSupportedExecutorTypes()
	for _, supportedType := range supportedTypes {
		if executorType == supportedType {
			return true
		}
	}
	return false
}

// SetDefaultExecutorType updates the default executor type
func (f *ExecutorFactory) SetDefaultExecutorType(executorType ExecutorType) error {
	if !f.ValidateExecutorType(executorType) {
		return fmt.Errorf("unsupported executor type: %s", executorType)
	}
	f.defaultExecutorType = executorType
	log.Printf("🔧 Default executor type updated to: %s", executorType)
	return nil
}

// GetDefaultExecutorType returns the current default executor type
func (f *ExecutorFactory) GetDefaultExecutorType() ExecutorType {
	return f.defaultExecutorType
}

// PrintPlatformProperties logs all platform properties for debugging
func (f *ExecutorFactory) PrintPlatformProperties(platform *remoteexecution.Platform) {
	if platform == nil {
		log.Printf("📋 Platform: nil")
		return
	}

	log.Printf("📋 Platform Properties (%d total):", len(platform.Properties))
	for i, property := range platform.Properties {
		log.Printf("  [%d] %s = %s", i, property.Name, property.Value)
	}
}
