package argfile

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// ParseArguments parses command line arguments and expands argument files.
// Supports @argfile, -flagfile=argfile, and --flagfile=argfile formats.
func ParseArguments(args []string) ([]string, error) {
	var result []string

	for _, arg := range args {
		expanded, err := expandArgument(arg)
		if err != nil {
			return nil, fmt.Errorf("failed to expand argument %q: %w", arg, err)
		}
		result = append(result, expanded...)
	}

	return result, nil
}

// expandArgument expands a single argument, handling argument files if needed
func expandArgument(arg string) ([]string, error) {
	// Handle @argfile format
	if strings.HasPrefix(arg, "@") {
		filename := arg[1:]
		return readArgumentFile(filename)
	}

	// Handle -flagfile=argfile format
	if strings.HasPrefix(arg, "-flagfile=") {
		filename := arg[10:] // len("-flagfile=") = 10
		return readArgumentFile(filename)
	}

	// Handle --flagfile=argfile format
	if strings.HasPrefix(arg, "--flagfile=") {
		filename := arg[11:] // len("--flagfile=") = 11
		return readArgumentFile(filename)
	}

	// Regular argument, return as-is
	return []string{arg}, nil
}

// readArgumentFile reads arguments from a file, one per line
func readArgumentFile(filename string) ([]string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open argument file %q: %w", filename, err)
	}
	defer file.Close()

	var args []string
	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// Skip empty lines and comments
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Handle quoted arguments (basic implementation)
		if strings.HasPrefix(line, "\"") && strings.HasSuffix(line, "\"") && len(line) > 1 {
			// Remove surrounding quotes
			line = line[1 : len(line)-1]
		}

		args = append(args, line)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read argument file %q: %w", filename, err)
	}

	return args, nil
}

// ParseArgumentsRecursive parses arguments with recursive argument file expansion.
// This handles cases where argument files themselves contain argument file references.
func ParseArgumentsRecursive(args []string) ([]string, error) {
	maxDepth := 10 // Prevent infinite recursion
	return parseArgumentsRecursiveWithDepth(args, 0, maxDepth)
}

func parseArgumentsRecursiveWithDepth(args []string, depth, maxDepth int) ([]string, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("argument file recursion depth exceeded (max: %d)", maxDepth)
	}

	var result []string
	hasArgFiles := false

	for _, arg := range args {
		expanded, err := expandArgument(arg)
		if err != nil {
			return nil, err
		}

		// Check if this expansion contained argument files
		for _, expandedArg := range expanded {
			if isArgumentFile(expandedArg) {
				hasArgFiles = true
			}
		}

		result = append(result, expanded...)
	}

	// If we found more argument files, recursively expand them
	if hasArgFiles {
		return parseArgumentsRecursiveWithDepth(result, depth+1, maxDepth)
	}

	return result, nil
}

// isArgumentFile checks if an argument is an argument file reference
func isArgumentFile(arg string) bool {
	return strings.HasPrefix(arg, "@") ||
		strings.HasPrefix(arg, "-flagfile=") ||
		strings.HasPrefix(arg, "--flagfile=")
}
