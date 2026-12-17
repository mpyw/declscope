import Lean.Data.Json
import Declscope

/-!
The model as a program, for the differential tests in `internal/` and
`internal/shrink/`. `declscopemodel rename-selections` prints one JSON object
per input of `RenameSelections.Row.all`, with the inputs and the verdict.
`declscopemodel shrink-judge` prints the table of `ShrinkClaim`, each row
judged twice.
-/

open Lean (Json toJson)
open Declscope

def Declscope.RenameSelections.Kind.name : RenameSelections.Kind → String
  | .method => "method"
  | .embedded => "embedded"

def Declscope.RenameSelections.Place.name : RenameSelections.Place → String
  | .h => "h"
  | .e1 => "e1"
  | .f1 => "f1"
  | .e2 => "e2"

def memberDeclJson : Option RenameSelections.Decl → Json
  | none => Json.null
  | some d => Json.mkObj [("place", toJson d.place.name), ("isMethod", toJson d.isMethod)]

def renameSelectionsRow (r : RenameSelections.Row) : Json :=
  Json.mkObj [
    ("kind", toJson r.kind.name),
    ("place", toJson r.place.name),
    ("newMember", memberDeclJson r.newMember),
    ("oldMember", memberDeclJson r.oldMember),
    ("asksOld", toJson r.asksOld),
    ("asksNew", toJson r.asksNew),
    ("offered", toJson r.verdict)]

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
  | ["rename-selections"] =>
    for r in RenameSelections.Row.all do out.putStrLn (renameSelectionsRow r).compress
    return 0
  | ["shrink-judge"] =>
    for r in ShrinkClaim.table do out.putStrLn (shrinkJudgeRow r).compress
    return 0
  | _ =>
    IO.eprintln "usage: declscopemodel rename-selections|shrink-judge"
    return 2
