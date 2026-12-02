package guest

import "os"

func display() string {
	if d := os.Getenv("DISPLAY"); d != "" {
		return d
	}
	return ":1"
}
