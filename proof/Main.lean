import Lean.Data.Json
import Declscope

/-!
The model as a program, for the differential tests in `internal/`. `declscopemodel naming`
prints one JSON object per input of `Naming.Input.all`, with the inputs and the verdicts.
`declscopemodel boundary` does the same for `BoundaryOff.Input.all`. `declscopemodel scope`,
`typefix`, `narrow` and `member` print the tables of `Scope`. `values` and `vocabulary`
print the tables of `Config`, and `filter` the table of `Filter`.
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

def Declscope.Scope.Scope.name : Scope.Scope → String
  | .shared => "shared"
  | .«private» => "private"

def Declscope.Scope.dirName : Scope.Dir → String
  | none => "none"
  | some s => s.name

def Declscope.Scope.Level.name : Scope.Level → String
  | .decl => "decl"
  | .block => "block"
  | .type => "type"
  | .file => "file"

def Declscope.Scope.Kind.name : Scope.Kind → String
  | .packageLevel => "packageLevel"
  | .member => "member"
  | .method => "method"

def Declscope.Scope.Mode.name : Scope.Mode → String
  | .off => "off"
  | .loose => "loose"
  | .strict => "strict"

def Declscope.Scope.Reach.name : Scope.Reach → String
  | .unreached => "unreached"
  | .unspelled => "unspelled"
  | .spelledInTest => "spelledInTest"
  | .spelled => "spelled"

def Declscope.Scope.Pass.name : Scope.Pass → String
  | .full => "full"
  | .«partial» => "partial"

def scopeRow (i : Scope.Input) : Json :=
  Json.mkObj [
    ("kind", toJson i.kind.name),
    ("exported", toJson i.exported),
    ("unexportedDefault", toJson i.unexportedDefault.name),
    ("decl", toJson (Scope.dirName i.decl)),
    ("block", toJson (Scope.dirName i.block)),
    ("type", toJson (Scope.dirName i.type)),
    ("file", toJson (Scope.dirName i.file)),
    ("scope", toJson i.scope.name),
    ("boundAt", toJson (i.boundAt.map (·.name) |>.getD "default")),
    ("decided", toJson i.decided)]

/-- The type's side of a run: its chain and the default. -/
def typeFields (r : Scope.Run) : List (String × Json) := [
  ("typeExported", toJson r.typeExported),
  ("unexportedDefault", toJson r.unexportedDefault.name),
  ("typeOwn", toJson (Scope.dirName r.typeOwn)),
  ("block", toJson (Scope.dirName r.block)),
  ("file", toJson (Scope.dirName r.file))]

def typeFixRow (r : Scope.Run) : Json :=
  Json.mkObj (typeFields r ++ [
    ("unused", toJson r.unused.name),
    ("members", Json.arr (r.members.map fun m => Json.mkObj [
      ("exported", toJson m.exported),
      ("own", toJson (Scope.dirName m.own))]).toArray),
    ("fixOffered", toJson r.typeFixOffered)])

def narrowRow : Scope.Pass × Scope.Run → Json
  | (p, r) => Json.mkObj [
    ("pass", toJson p.name),
    ("surplus", toJson r.surplus.name),
    ("unexportedDefault", toJson r.unexportedDefault.name),
    ("blind", toJson r.blind),
    ("members", Json.arr (r.members.map fun m => Json.mkObj [
      ("exported", toJson m.exported),
      ("own", toJson (Scope.dirName m.own)),
      ("reach", toJson m.reach.name),
      ("excused", toJson m.excused),
      ("narrowed", toJson (r.narrowable p m))]).toArray)]

def memberRow : Scope.Pass × Bool × Scope.Run × Scope.Member → Json
  | (p, widened, r, m) => Json.mkObj ([
    ("pass", toJson p.name),
    ("widened", toJson widened)] ++ typeFields r ++ [
    ("exported", toJson m.exported),
    ("own", toJson (Scope.dirName m.own)),
    ("gate", toJson (r.memberGate p widened m))])

def Declscope.Config.Value.name : Config.Value → String
  | .builtin => "builtin"
  | .first => "first"
  | .second => "second"

def valueRow (c : List (Option Config.Value)) : Json :=
  Json.mkObj [
    ("chain", Json.arr (c.map fun s => toJson (s.map (·.name) |>.getD "unset")).toArray),
    ("value", toJson (Config.pick c .builtin).name)]

def Declscope.Config.Word.name : Config.Word → String
  | .w1 => "w1"
  | .w2 => "w2"

def wordsJson (ws : List Config.Word) : Json := Json.arr (ws.map fun w => toJson w.name).toArray

def entryJson : Config.Entry Config.Word → Json
  | none => Json.null
  | some ws => wordsJson ws

def vocabularyRow (c : List Config.VocabFile) : Json :=
  Json.mkObj [
    ("chain", Json.arr (c.map fun f => Json.mkObj [
      ("a", entryJson f.a),
      ("b", entryJson f.b)]).toArray),
    ("a", wordsJson (Config.vocabulary (c.map (·.at)) .a)),
    ("b", wordsJson (Config.vocabulary (c.map (·.at)) .b))]

def filterRow (c : List Filter.Level) : Json :=
  Json.mkObj [
    ("chain", Json.arr (c.map fun l => Json.mkObj [
      ("only", toJson l.only),
      ("omit", toJson l.omits)]).toArray),
    ("skips", toJson (Filter.resolve c).skips),
    ("cancelled", toJson (Filter.resolve c).cancelledAbove),
    ("nearestOnly", toJson ((Filter.nearestOnly c).map Int.ofNat |>.getD (-1)))]

def main (args : List String) : IO UInt32 := do
  let out ← IO.getStdout
  match args with
  | ["naming"] =>
    for i in Naming.Input.all do out.putStrLn (namingRow i).compress
    return 0
  | ["boundary"] =>
    for i in BoundaryOff.Input.all do out.putStrLn (boundaryRow i).compress
    return 0
  | ["scope"] =>
    for i in Scope.Input.all do out.putStrLn (scopeRow i).compress
    return 0
  | ["typefix"] =>
    for r in Scope.Run.typeFixTable do out.putStrLn (typeFixRow r).compress
    return 0
  | ["narrow"] =>
    for r in Scope.Run.narrowTable do out.putStrLn (narrowRow r).compress
    return 0
  | ["member"] =>
    for r in Scope.Run.memberTable do out.putStrLn (memberRow r).compress
    return 0
  | ["values"] =>
    for c in Config.valueTable do out.putStrLn (valueRow c).compress
    return 0
  | ["vocabulary"] =>
    for c in Config.vocabTable do out.putStrLn (vocabularyRow c).compress
    return 0
  | ["filter"] =>
    for c in Filter.table do out.putStrLn (filterRow c).compress
    return 0
  | _ =>
    IO.eprintln "usage: declscopemodel naming|boundary|scope|typefix|narrow|member|values|vocabulary|filter"
    return 2
