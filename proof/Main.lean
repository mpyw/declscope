import Lean.Data.Json
import Declscope

/-!
The model as a program, for the differential test in `internal/shrink/`.
`declscopemodel shrink-judge` prints the table of `ShrinkClaim`, each row
judged twice.
-/

open Lean (Json toJson)
open Declscope

def Declscope.ShrinkSettle.Kind.name : ShrinkSettle.Kind → String
  | .func => "func"
  | .type => "type"
  | .method => "method"
  | .value => "value"

def Declscope.ShrinkClaim.Status.name : ShrinkClaim.Status → String
  | .gone => "gone"
  | .silent => "silent"
  | .fix => "fix"
  | .base => "base"
  | .kept => "kept"
  | .sibling => "sibling"
  | .taken => "taken"

def constSetJson : Option ShrinkSettle.ConstSet → Json
  | none => Json.null
  | some s => Json.mkObj [("id", toJson s.id), ("type", toJson s.typ)]

def shrinkJudgeRow (r : ShrinkClaim.Row) : Json :=
  let (s₁, s₂) := r.judge
  Json.mkObj [
    ("nodes", Json.arr (r.map fun n => Json.mkObj [
      ("kind", toJson n.decl.kind.name),
      ("outside", toJson n.decl.outside),
      ("judged", toJson n.judged),
      ("edges", toJson n.decl.edges),
      ("set", constSetJson n.decl.set),
      ("name", toJson n.name),
      ("memberName", toJson n.memberName),
      ("holds", toJson n.holds)]).toArray),
    ("first", Json.arr (s₁.map fun s => toJson s.name).toArray),
    ("second", Json.arr (s₂.map fun s => toJson s.name).toArray)]

def main (args : List String) : IO UInt32 := do
  let out ← IO.getStdout
  match args with
  | ["shrink-judge"] =>
    for r in ShrinkClaim.table do out.putStrLn (shrinkJudgeRow r).compress
    return 0
  | _ =>
    IO.eprintln "usage: declscopemodel shrink-judge"
    return 2
