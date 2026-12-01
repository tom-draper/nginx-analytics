package logs

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/tom-draper/nginx-analytics/agent/pkg/logger"
)

const maxLogLineSize = 10 * 1024 * 1024
const maxConcurrentFileReads = 8

type Position struct {
	Position int64  `json:"position"`
	Filename string `json:"filename,omitempty"`
	FileID   string `json:"fileId,omitempty"`
}

type LogResult struct {
	Logs      []string   `json:"logs"`
	Positions []Position `json:"positions,omitempty"`
}

func isNumericExtension(ext string) bool {
	if len(ext) < 2 || ext[0] != '.' {
		return false
	}
	_, err := strconv.Atoi(ext[1:])
	return err == nil
}

func isRotatedLogFile(name string) bool {
	ext := filepath.Ext(name)
	if !isNumericExtension(ext) {
		return false
	}
	return strings.HasSuffix(strings.TrimSuffix(name, ext), ".log")
}

func GetLogs(path string, positions []Position, isErrorLog bool, includeCompressed bool) (LogResult, error) {
	// Check if we're serving a directory or a single file
	fileInfo, err := os.Stat(path)
	if err != nil {
		return LogResult{}, fmt.Errorf("path error: %w", err)
	}

	var result LogResult
	if fileInfo.IsDir() {
		// Serve logs from directory
		result, err = GetDirectoryLogs(path, positions, isErrorLog, includeCompressed)
	} else {
		// Serve a single log file
		singlePos := int64(0)
		if len(positions) > 0 {
			singlePos = positions[0].Position
		}
		result, err = GetLog(path, singlePos)
	}

	return result, err
}

func GetLog(filePath string, position int64) (LogResult, error) {
	// Check if file exists
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		logger.Log.Println("File not found")
		return LogResult{}, fmt.Errorf("file not found: %s", filePath)
	}

	var result LogResult
	var err error

	// Handle different file types
	if strings.HasSuffix(filePath, ".gz") {
		result, err = readCompressedLogFile(filePath)
		if err != nil {
			return LogResult{}, fmt.Errorf("error reading compressed log file: %w", err)
		}
	} else {
		result, err = readLogFile(filePath, position)
		if err != nil {
			return LogResult{}, fmt.Errorf("error reading log file: %w", err)
		}
	}

	return result, nil
}

func readLogFile(filePath string, position int64) (LogResult, error) {
	// Get file info
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return LogResult{}, err
	}

	fileSize := fileInfo.Size()

	// A rotated log may be truncated or replaced. Start from the beginning
	// rather than retaining an offset that can no longer be reached.
	if position > fileSize {
		position = 0
	}

	// If position is at the file size, there are no new logs.
	if position == fileSize {
		return LogResult{Logs: []string{}, Positions: []Position{{Position: position}}}, nil
	}

	// Open file for reading
	file, err := os.Open(filePath)
	if err != nil {
		return LogResult{}, err
	}
	defer file.Close()

	// Seek to position
	if _, err = file.Seek(position, 0); err != nil {
		return LogResult{}, err
	}

	var logs []string
	scanner := newLogScanner(file)
	for scanner.Scan() {
		if line := scanner.Text(); line != "" {
			logs = append(logs, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return LogResult{}, err
	}

	newPosition := fileSize
	lastByte := []byte{0}
	if _, err := file.ReadAt(lastByte, fileSize-1); err != nil {
		return LogResult{}, err
	}
	if lastByte[0] != '\n' {
		if len(logs) > 0 {
			newPosition -= int64(len(logs[len(logs)-1]))
			logs = logs[:len(logs)-1]
		} else {
			newPosition = position
		}
	}

	return LogResult{
		Logs:      logs,
		Positions: []Position{{Position: newPosition}},
	}, nil
}

func readCompressedLogFile(filePath string) (LogResult, error) {
	// Open file
	file, err := os.Open(filePath)
	if err != nil {
		return LogResult{}, err
	}
	defer file.Close()

	// Create gzip reader
	gzReader, err := gzip.NewReader(file)
	if err != nil {
		return LogResult{}, err
	}
	defer gzReader.Close()

	var logs []string
	scanner := newLogScanner(gzReader)
	for scanner.Scan() {
		if line := scanner.Text(); line != "" {
			logs = append(logs, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return LogResult{}, err
	}

	return LogResult{
		Logs:      logs,
		Positions: []Position{{Position: 0}}, // Always return 0 as position for gzipped files
	}, nil
}

func newLogScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), maxLogLineSize)
	return scanner
}

func GetDirectoryLogs(dirPath string, positions []Position, isErrorLog bool, includeCompressed bool) (LogResult, error) {
	var fileLogs [][]string
	newPositions, err := readDirectoryLogs(dirPath, positions, isErrorLog, includeCompressed, func(count int) {
		fileLogs = make([][]string, count)
	}, func(index int, lines []string) {
		fileLogs[index] = lines
	})
	if err != nil {
		return LogResult{}, err
	}
	if fileLogs == nil {
		return LogResult{Logs: []string{}}, nil
	}

	// Collect results in file order
	total := 0
	for _, lines := range fileLogs {
		total += len(lines)
	}
	var allLogs []string
	if total > 0 {
		allLogs = make([]string, 0, total)
		for _, lines := range fileLogs {
			allLogs = append(allLogs, lines...)
		}
	}

	return LogResult{
		Logs:      allLogs,
		Positions: newPositions,
	}, nil
}

// ReadLogs reads logs like GetLogs but passes each file's lines to fn rather
// than collecting them all, so callers can process and release one file at a
// time. fn may be called concurrently; index is the file's position in name
// order. It returns the updated read positions.
func ReadLogs(path string, positions []Position, isErrorLog bool, includeCompressed bool, fn func(index int, lines []string)) ([]Position, error) {
	fileInfo, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("path error: %w", err)
	}
	if fileInfo.IsDir() {
		return readDirectoryLogs(path, positions, isErrorLog, includeCompressed, nil, fn)
	}

	singlePos := int64(0)
	if len(positions) > 0 {
		singlePos = positions[0].Position
	}
	result, err := GetLog(path, singlePos)
	if err != nil {
		return nil, err
	}
	fn(0, result.Logs)
	return result.Positions, nil
}

// readDirectoryLogs reads the log files in dirPath concurrently and passes
// each file's lines to fn. start, if set, is called with the number of files
// before any reads begin.
func readDirectoryLogs(dirPath string, positions []Position, isErrorLog bool, includeCompressed bool, start func(count int), fn func(index int, lines []string)) ([]Position, error) {
	// Read directory entries
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory: %w", err)
	}

	// Filter log files
	var logFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fileName := entry.Name()
		// Check if it's a log file
		isLogFile := strings.HasSuffix(fileName, ".log")
		isGzipFile := strings.HasSuffix(fileName, ".gz")
		isRotated := isRotatedLogFile(fileName)

		// Filter by log type and extension
		if (isLogFile || isRotated || (isGzipFile && includeCompressed)) &&
			(isErrorLog && strings.Contains(fileName, "error") || !isErrorLog && !strings.Contains(fileName, "error")) {
			logFiles = append(logFiles, fileName)
		}
	}

	// Sort log files alphabetically
	sort.Strings(logFiles)

	if len(logFiles) == 0 {
		return nil, nil
	}

	// Initialize file positions
	filePositions, err := initializeFilePositions(dirPath, logFiles, positions)
	if err != nil {
		return nil, err
	}
	if start != nil {
		start(len(filePositions))
	}

	type fileResult struct {
		position Position
		hasPos   bool
	}

	// Read all files concurrently
	results := make([]fileResult, len(filePositions))
	var wg sync.WaitGroup

	workers := min(maxConcurrentFileReads, len(filePositions))
	jobs := make(chan int)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				filePos := filePositions[i]
				isGzFile := strings.HasSuffix(filePos.Filename, ".gz")
				if isGzFile && !includeCompressed {
					continue
				}

				fullPath := filepath.Join(dirPath, filePos.Filename)
				isGz := strings.HasSuffix(filePos.Filename, ".gz")

				var result LogResult
				var err error
				if isGz {
					result, err = readCompressedLogFile(fullPath)
				} else {
					result, err = readLogFile(fullPath, filePos.Position)
				}
				if err != nil {
					logger.Log.Printf("Error reading file %s: %v", fullPath, err)
					continue
				}

				fn(i, result.Logs)
				var r fileResult
				if !strings.HasSuffix(filePos.Filename, ".gz") {
					var pos int64
					if len(result.Positions) > 0 {
						pos = result.Positions[0].Position
					}
					r.position = Position{Filename: filePos.Filename, Position: pos, FileID: filePos.FileID}
					r.hasPos = true
				}
				results[i] = r
			}
		}()
	}
	for i := range filePositions {
		jobs <- i
	}
	close(jobs)

	wg.Wait()

	var newPositions []Position
	for _, r := range results {
		if r.hasPos {
			newPositions = append(newPositions, r.position)
		}
	}
	return newPositions, nil
}

// initializeFilePositions initializes positions for each log file
func initializeFilePositions(dirPath string, logFiles []string, positions []Position) ([]Position, error) {
	positionsByID := make(map[string]int64, len(positions))
	positionsByFilename := make(map[string]int64, len(positions))
	for _, pos := range positions {
		if pos.FileID != "" {
			positionsByID[pos.FileID] = pos.Position
		} else {
			positionsByFilename[pos.Filename] = pos.Position
		}
	}

	filePositions := make([]Position, len(logFiles))
	sizes := make(map[string]int64, len(logFiles))
	tracked := make(map[string]bool, len(logFiles))
	for i, filename := range logFiles {
		position := int64(0)
		fileID := ""
		if !strings.HasSuffix(filename, ".gz") {
			info, err := os.Stat(filepath.Join(dirPath, filename))
			if err != nil {
				return nil, err
			}
			fileID = fileIDFromInfo(info)
			sizes[filename] = info.Size()
			if existingPosition, ok := positionsByID[fileID]; ok && fileID != "" {
				position = existingPosition
				tracked[filename] = true
			} else if existingPosition, ok := positionsByFilename[filename]; ok {
				position = existingPosition
				tracked[filename] = true
			}
		}
		filePositions[i] = Position{Filename: filename, Position: position, FileID: fileID}
	}

	resumeCopiedLogs(filePositions, sizes, tracked)
	return filePositions, nil
}

// resumeCopiedLogs handles logrotate's copytruncate, which copies the active
// log to name.1 and truncates the original in place. The copy is a new file,
// so it would otherwise be read from the start, duplicating everything
// already read from the original. When a tracked file has shrunk below its
// read position and an untracked name.1 is at least that long, the copy
// resumes from the original's position instead.
func resumeCopiedLogs(filePositions []Position, sizes map[string]int64, tracked map[string]bool) {
	indexByName := make(map[string]int, len(filePositions))
	for i, pos := range filePositions {
		indexByName[pos.Filename] = i
	}
	for _, pos := range filePositions {
		size, ok := sizes[pos.Filename]
		if !ok || !tracked[pos.Filename] || size >= pos.Position {
			continue
		}
		copyName := pos.Filename + ".1"
		j, ok := indexByName[copyName]
		if !ok || tracked[copyName] || sizes[copyName] < pos.Position {
			continue
		}
		filePositions[j].Position = pos.Position
	}
}

func fileIDFromInfo(info os.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Ino == 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}
