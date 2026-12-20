(module
  (import "host" "onElapsed" (func $onElapsed (param i32)))
  (global $elapsed (mut i32) (i32.const 0))
  (global $count (mut i32) (i32.const 0))
  (func (export "addStageSeconds") (param $seconds i32)
    global.get $elapsed
    local.get $seconds
    i32.add
    global.set $elapsed
    global.get $count
    i32.const 1
    i32.add
    global.set $count
    global.get $elapsed
    call $onElapsed)
  ;; Integer quotient, rounded down for nonnegative durations.
  (func (export "averageStageSeconds") (result i32)
    global.get $elapsed
    global.get $count
    i32.div_u))
