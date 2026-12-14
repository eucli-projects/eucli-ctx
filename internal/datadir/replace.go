package datadir

import (
	"os"
	"time"
)

func replaceFile(tmpPath, targetPath string) error {
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		err = os.Rename(tmpPath, targetPath)
		if err == nil {
			return nil
		}
		timer := time.NewTimer(time.Duration(5*(attempt+1)) * time.Millisecond)
		<-timer.C
	}
	return err
}
