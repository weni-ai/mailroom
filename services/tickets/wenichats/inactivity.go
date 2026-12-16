package wenichats

import (
	"context"
	"sync"
	"time"

	"github.com/nyaruka/mailroom"
	"github.com/nyaruka/mailroom/core/tasks/handler"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/utils/cron"
)

const (
	sellerAttendanceLock         = "wa_seller_attendance"
	sellerAttendanceCronInterval = time.Minute
	sellerAttendanceCronTimeout  = 5 * time.Minute
)

func init() {
	mailroom.AddInitFunction(startSellerAttendanceCron)
}

// startSellerAttendanceCron finishes rooms that failed open and closes seller attendances
// that have been idle for the sector's inactivity time. One instance holds the Redis lock.
func startSellerAttendanceCron(rt *runtime.Runtime, wg *sync.WaitGroup, quit chan bool) error {
	cron.Start(quit, rt, sellerAttendanceLock, sellerAttendanceCronInterval, false, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), sellerAttendanceCronTimeout)
		defer cancel()
		return handler.RunSellerAttendance(ctx, rt)
	})
	return nil
}
