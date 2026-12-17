package gbatis

import "time"

// timeNow 返回当前时间。Engine 通过 WithClock 注入的时钟会覆盖此处的行为，
// 此函数仅作为无法获取引擎时钟时的兜底。
var timeNow = time.Now
