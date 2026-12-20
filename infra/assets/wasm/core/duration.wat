(module
  (func (export "sumSeconds") (param $buildSeconds i32) (param $testSeconds i32) (result i32)
    local.get $buildSeconds
    local.get $testSeconds
    i32.add))
