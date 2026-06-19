package domain

// SerialPort abstracts a COM port connection.
type SerialPort interface {
	Write(data []byte) (int, error)
	Read(buf []byte) (int, error)
	Close() error
}
