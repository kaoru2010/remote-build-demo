//go:generate protoc --go_out=. --go_opt=paths=source_relative ../../proto/bazel/worker_protocol.proto

package protocol

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"
)

// ReadLengthPrefixedMessage reads a length-prefixed protobuf message from the reader.
// The format is: [4-byte length in little-endian][protobuf message]
func ReadLengthPrefixedMessage(reader io.Reader, message proto.Message) error {
	// Read the 4-byte length prefix
	var length uint32
	err := binary.Read(reader, binary.LittleEndian, &length)
	if err != nil {
		return fmt.Errorf("failed to read length prefix: %w", err)
	}

	// Read the protobuf message
	data := make([]byte, length)
	_, err = io.ReadFull(reader, data)
	if err != nil {
		return fmt.Errorf("failed to read message data: %w", err)
	}

	// Unmarshal the protobuf message
	err = proto.Unmarshal(data, message)
	if err != nil {
		return fmt.Errorf("failed to unmarshal protobuf: %w", err)
	}

	return nil
}

// WriteLengthPrefixedMessage writes a length-prefixed protobuf message to the writer.
// The format is: [4-byte length in little-endian][protobuf message]
func WriteLengthPrefixedMessage(writer io.Writer, message proto.Message) error {
	// Marshal the protobuf message
	data, err := proto.Marshal(message)
	if err != nil {
		return fmt.Errorf("failed to marshal protobuf: %w", err)
	}

	// Write the 4-byte length prefix
	length := uint32(len(data))
	err = binary.Write(writer, binary.LittleEndian, length)
	if err != nil {
		return fmt.Errorf("failed to write length prefix: %w", err)
	}

	// Write the protobuf message
	_, err = writer.Write(data)
	if err != nil {
		return fmt.Errorf("failed to write message data: %w", err)
	}

	// Ensure data is flushed if writer is buffered
	if flusher, ok := writer.(interface{ Flush() error }); ok {
		err = flusher.Flush()
		if err != nil {
			return fmt.Errorf("failed to flush writer: %w", err)
		}
	}

	return nil
}

// MessageReader provides a convenient interface for reading length-prefixed messages
type MessageReader struct {
	reader *bufio.Reader
}

// NewMessageReader creates a new MessageReader
func NewMessageReader(reader io.Reader) *MessageReader {
	return &MessageReader{
		reader: bufio.NewReader(reader),
	}
}

// ReadMessage reads a length-prefixed protobuf message
func (mr *MessageReader) ReadMessage(message proto.Message) error {
	return ReadLengthPrefixedMessage(mr.reader, message)
}

// MessageWriter provides a convenient interface for writing length-prefixed messages
type MessageWriter struct {
	writer *bufio.Writer
}

// NewMessageWriter creates a new MessageWriter
func NewMessageWriter(writer io.Writer) *MessageWriter {
	return &MessageWriter{
		writer: bufio.NewWriter(writer),
	}
}

// WriteMessage writes a length-prefixed protobuf message
func (mw *MessageWriter) WriteMessage(message proto.Message) error {
	return WriteLengthPrefixedMessage(mw.writer, message)
}

// Flush ensures all buffered data is written
func (mw *MessageWriter) Flush() error {
	return mw.writer.Flush()
}
