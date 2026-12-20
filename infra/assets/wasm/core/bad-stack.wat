;; Deliberately invalid fixture: i32.add needs two i32 operands.
(module (func (result i32)
  i32.const 3
  f32.const 2
  i32.add))
