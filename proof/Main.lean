import Lean.Data.Json
import Declscope

/-!
The model as a program, for the differential tests in `internal/`. `declscopemodel naming`
prints one JSON object per input of `Naming.Input.all`, with the inputs and the verdicts.
`declscopemodel boundary` does the same for `BoundaryOff.Input.all`.
-/

open Lean (Json toJson)
open Declscope

def Declscope.Naming.Qualify.name : Naming.Qualify → String
  | .never => "never"
  | .onDemand => "ondemand"
  | .always => "always"

def Declscope.Naming.Kind.name : Naming.Kind → String
  | .packageLevelDecl => "packageLevelDecl"
  | .toolchainFunc => "toolchainFunc"
  | .member => "member"
  | .colocatedMethod => "colocatedMethod"
  | .foreignMethod => "foreignMethod"

def Declscope.Naming.InName.name : Naming.InName → String
  | .absent => "absent"
  | .inside => "inside"
  | .atStart => "atStart"
  | .equal => "equal"

def namingRow (i : Naming.Input) : Json :=
  Json.mkObj [
    ("mode", toJson i.mode.name),
    ("namingExported", toJson i.namingExported),
    ("manyNonTest", toJson i.manyNonTest),
    ("manyWithTests", toJson i.manyWithTests),
    ("inTestFile", toJson i.inTestFile),
    ("kind", toJson i.kind.name),
    ("exported", toJson i.exported),
    ("canPrefix", toJson i.canPrefix),
    ("isCore", toJson i.isCore),
    ("inName", toJson i.inName.name),
    ("guardPasses", toJson i.guardPasses),
    ("fixOn", toJson i.fixOn),
    ("applies", toJson i.applies),
    ("fires", toJson i.fires),
    ("fixable", toJson i.fixable),
    ("fixOffered", toJson i.fixOffered)]

def Declscope.BoundaryOff.Scope.name : BoundaryOff.Scope → String
  | .shared => "shared"
  | .«private» => "private"

def Declscope.BoundaryOff.Ref.name : BoundaryOff.Ref → String
  | .nowhere => "nowhere"
  | .sameNamespace => "sameNamespace"
  | .otherNamespace => "otherNamespace"

def boundaryRow (i : BoundaryOff.Input) : Json :=
  Json.mkObj [
    ("boundaryOff", toJson i.boundaryOff),
    ("surplusOff", toJson i.surplusOff),
    ("scope", toJson i.scope.name),
    ("ref", toJson i.ref.name),
    ("sharedDirective", toJson i.sharedDirective),
    ("seesEveryFile", toJson i.seesEveryFile),
    ("boundaryFires", toJson i.boundaryFires),
    ("surplusFires", toJson i.surplusFires)]

def main (args : List String) : IO UInt32 := do
  let out ← IO.getStdout
  match args with
  | ["naming"] =>
    for i in Naming.Input.all do out.putStrLn (namingRow i).compress
    return 0
  | ["boundary"] =>
    for i in BoundaryOff.Input.all do out.putStrLn (boundaryRow i).compress
    return 0
  | _ =>
    IO.eprintln "usage: declscopemodel naming|boundary"
    return 2
