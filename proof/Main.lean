import Lean.Data.Json
import Declscope

/-!
The model as a program, for the differential tests in `internal/`. `declscopemodel naming`
prints one JSON object per input of `Naming.Input.all`, with the inputs and the verdicts.
`declscopemodel boundary` does the same for `BoundaryOff.Input.all`. `declscopemodel scope`,
`typefix`, `narrow` and `member` print the tables of `Scope`. `values` and `vocabulary`
print the tables of `Config`, and `filter` the table of `Filter`. `unused` and `removal` print
the tables of `Unused`, `surplus` the table of `Surplus`, and `ignore` the table of
`UnusedIgnore`. `rename-guarded`, `rename-reach`, `rename-selections` and `rename-reserved`
print the tables of the four rename models. `shrink` prints the table of `Shrink`, and
`shrink-judge` the table of `ShrinkClaim`, each row judged twice. `shrink-ignore` prints the table of `ShrinkIgnore`,
and `ignore-unseen` the table of `UnusedIgnoreUnseen`, each row with the verdict of every
configuration of its two constrained files.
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

def verdictJson : Option Unused.Verdict → Json
  | none => Json.null
  | some (u, f) => Json.mkObj [("unused", toJson u), ("fix", toJson f)]

def unusedRow (L : Unused.Layout) : Json :=
  Json.mkObj [
    ("unexportedDefault", toJson L.unexportedDefault.name),
    ("unused", toJson L.unused.name),
    ("surplus", toJson L.surplus),
    ("file", toJson (Scope.dirName L.file)),
    ("block", toJson (Scope.dirName L.block)),
    ("typeOwn", toJson (Scope.dirName L.typeOwn)),
    ("typeExported", toJson L.typeExported),
    ("fields", Json.arr (L.fields.map fun f => Json.mkObj [
      ("exported", toJson f.1),
      ("own", toJson (Scope.dirName f.2)),
      ("verdict", verdictJson (L.fieldVerdict f))]).toArray),
    ("fileVerdict", verdictJson L.fileVerdict),
    ("blockVerdict", verdictJson L.blockVerdict),
    ("typeVerdict", verdictJson L.typeVerdict)]

def removalRow (g : Unused.Guarded) : Json :=
  Json.mkObj [
    ("stated", toJson g.stated.name),
    ("unexportedDefault", toJson g.unexportedDefault.name),
    ("fieldExported", toJson g.fieldExported),
    ("fieldReach", toJson g.fieldReach.name),
    ("typeReach", toJson g.typeReach.name),
    ("testFiles", toJson g.testFiles),
    ("boundary", toJson g.boundary),
    ("surplus", toJson g.surplus),
    ("surplusIgnored", toJson g.surplusIgnored),
    ("full", toJson (g.removal.offered .full)),
    ("partial", toJson (g.removal.offered .«partial»))]

def Declscope.UnusedIgnore.Names.name : UnusedIgnore.Names → String
  | .otherRules => "otherRules"
  | .unused => "unused"
  | .bare => "bare"

def ignoresJson (is : List UnusedIgnore.Ignore) (vs : List Bool) : Json :=
  Json.arr ((is.zip vs).map fun (i, v) => Json.mkObj [
    ("names", toJson i.names.name),
    ("silenced", toJson i.silenced),
    ("reported", toJson v)]).toArray

def ignoreRow (F : UnusedIgnore.File) : Json :=
  Json.mkObj [
    ("fileLevel", ignoresJson F.fileLevel F.fileVerdicts),
    ("groups", Json.arr ((F.groups.zip F.groupVerdicts).map fun (g, vs) =>
      ignoresJson g vs).toArray)]

def surplusRow (L : Surplus.Layout) : Json :=
  Json.mkObj [
    ("unexportedDefault", toJson L.unexportedDefault.name),
    ("surplus", toJson L.surplus.name),
    ("unused", toJson L.unused.name),
    ("seesAll", toJson L.seesAll),
    ("file", toJson (Scope.dirName L.file)),
    ("block", toJson (Scope.dirName L.block)),
    ("specs", Json.arr (L.specs.map fun x => Json.mkObj [
      ("exported", toJson x.exported),
      ("own", toJson (Scope.dirName x.own)),
      ("reached", toJson x.reached),
      ("ownLoose", toJson (L.looseOwn x)),
      ("strict", toJson (L.strict x)),
      ("fix", toJson (L.fix x))]).toArray),
    ("fileLoose", toJson (L.looseAt .file L.file)),
    ("blockLoose", toJson (L.looseAt .block L.block))]

def Declscope.RenameGuarded.Name.name : RenameGuarded.Name → String
  | .old => "old"
  | .new => "new"
  | .other => "other"

def namesJson (ns : List RenameGuarded.Name) : Json := Json.arr (ns.map fun n => toJson n.name).toArray

def renameGuardedRow (r : RenameGuarded.Row) : Json :=
  Json.mkObj [
    ("newPredeclared", toJson r.newPredeclared),
    ("decls", namesJson r.decls),
    ("imports", Json.arr (r.imports.map namesJson).toArray),
    ("ref", match r.ref with
      | none => Json.null
      | some (f, ls) => Json.mkObj [("file", toJson f), ("locals", namesJson ls)]),
    ("offered", toJson r.verdict)]

def Declscope.RenameReach.Kind.name : RenameReach.Kind → String
  | .rewritten => "rewritten"
  | .uncollected => "uncollected"
  | .unseenTest => "unseenTest"
  | .buildExcluded => "buildExcluded"
  | .nonGo => "nonGo"

def renameReachRow (fs : List RenameReach.File) : Json :=
  Json.mkObj [
    ("files", Json.arr (fs.map fun f => Json.mkObj [
      ("kind", toJson f.kind.name),
      ("writesOld", toJson f.writesOld),
      ("declaresNew", toJson f.declaresNew),
      ("linksOld", toJson f.linksOld)]).toArray),
    ("offered", toJson (RenameReach.guard fs))]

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

def Declscope.RenameReserved.Word.name : RenameReserved.Word → String
  | .a => "a"
  | .b => "b"
  | .c => "c"
  | .f1 => "f1"
  | .f2 => "f2"

def renameReservedRow (r : RenameReserved.Row) : Json :=
  Json.mkObj [
    ("first", Json.arr #[toJson r.first.1.name, toJson r.first.2.name]),
    ("second", Json.arr #[toJson (r.second.1.map (·.name)), toJson (r.second.2.map (·.name))]),
    ("names", Json.arr (r.names.map fun w => toJson w.name).toArray)]

def Declscope.Shrink.Kind.name : Shrink.Kind → String
  | .value => "value"
  | .type => "type"
  | .method => "method"
  | .field => "field"

def Declscope.Shrink.Placement.name : Shrink.Placement → String
  | .internal => "internal"
  | .notInternal => "notInternal"
  | .mainPackage => "mainPackage"
  | .nonGoFiles => "nonGoFiles"
  | .unreadModule => "unreadModule"
  | .loadError => "loadError"

def Declscope.Shrink.Outside.name : Shrink.Outside → String
  | .none => "none"
  | .spelled => "spelled"
  | .externalTestOnly => "externalTestOnly"
  | .excludedQualified => "excludedQualified"

def Declscope.Shrink.Doubt.name : Shrink.Doubt → String
  | .none => "none"
  | .excludedName => "excludedName"
  | .guessed => "guessed"
  | .nestedBuild => "nestedBuild"

def Declscope.Shrink.Report.name : Shrink.Report → String
  | .silent => "silent"
  | .unused => "unused"
  | .testOnly => "testOnly"

def shrinkRow (i : Shrink.Input) : Json :=
  Json.mkObj [
    ("kind", toJson i.uses.kind.name),
    ("placement", toJson i.uses.placement.name),
    ("outside", toJson i.uses.outside.name),
    ("exposed", toJson i.uses.exposed),
    ("satisfied", toJson i.uses.satisfied),
    ("escapes", toJson i.uses.escapes),
    ("doubt", toJson i.doubt.name),
    ("excludedFile", toJson i.blockers.excludedFile),
    ("generatedRef", toJson i.blockers.generatedRef),
    ("renameUnsafe", toJson i.blockers.renameUnsafe),
    ("keptByAnExport", toJson i.blockers.keptByAnExport),
    ("report", toJson i.uses.report.name),
    ("fix", toJson i.fix)]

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

def shrinkJudgeRow (r : ShrinkClaim.Row) : Json :=
  let (s₁, s₂) := r.judge
  Json.mkObj [
    ("nodes", Json.arr (r.map fun n => Json.mkObj [
      ("kind", toJson n.decl.kind.name),
      ("outside", toJson n.decl.outside),
      ("judged", toJson n.judged),
      ("edges", toJson n.decl.edges),
      ("set", toJson n.decl.set),
      ("name", toJson n.name)]).toArray),
    ("first", Json.arr (s₁.map fun s => toJson s.name).toArray),
    ("second", Json.arr (s₂.map fun s => toJson s.name).toArray)]

def Declscope.ShrinkIgnore.Kind.name : ShrinkIgnore.Kind → String
  | .member => "member"
  | .other => "other"

def shrinkIgnoreRow (d : ShrinkIgnore.Decl) : Json :=
  Json.mkObj [
    ("kind", toJson d.kind.name),
    ("namedFree", toJson d.namedFree),
    ("unnamedFree", toJson d.unnamedFree),
    ("files", Json.arr (d.files.map fun f => Json.mkObj [
      ("named", toJson f.named),
      ("unnamed", toJson f.unnamed),
      ("extTest", toJson f.extTest),
      ("near", toJson f.near)]).toArray),
    ("runs", Json.arr (ShrinkIgnore.configs.map fun b => Json.mkObj [
      ("builds", Json.arr #[toJson b.1, toJson b.2]),
      ("reported", toJson (d.reported (ShrinkIgnore.config b))),
      ("unused", toJson (d.unused (ShrinkIgnore.config b)))]).toArray)]

def Declscope.UnusedIgnoreUnseen.Rule.name : UnusedIgnoreUnseen.Rule → String
  | .boundary => "boundary"
  | .surplus => "surplus"
  | .other => "other"

def Declscope.UnusedIgnoreUnseen.Use.name : UnusedIgnoreUnseen.Use → String
  | .none => "none"
  | .written => "written"
  | .crosses => "crosses"

def ignoreUnseenRow (d : UnusedIgnoreUnseen.Decl) : Json :=
  Json.mkObj [
    ("rule", toJson d.rule.name),
    ("isField", toJson d.isField),
    ("seenCrossing", toJson d.seenCrossing),
    ("otherFires", toJson d.otherFires),
    ("files", Json.arr (d.files.map fun f => Json.mkObj [
      ("name", toJson f.name.name),
      ("typeName", toJson f.typeName.name),
      ("container", toJson f.container.name)]).toArray),
    ("runs", Json.arr (UnusedIgnoreUnseen.configs.map fun b => Json.mkObj [
      ("reads", Json.arr #[toJson b.1, toJson b.2]),
      ("unused", toJson (d.unused (UnusedIgnoreUnseen.config b)))]).toArray)]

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
  | ["unused"] =>
    for L in Unused.Layout.all do out.putStrLn (unusedRow L).compress
    return 0
  | ["removal"] =>
    for g in Unused.Guarded.all do out.putStrLn (removalRow g).compress
    return 0
  | ["ignore"] =>
    for F in UnusedIgnore.File.all do out.putStrLn (ignoreRow F).compress
    return 0
  | ["surplus"] =>
    for L in Surplus.Layout.all do out.putStrLn (surplusRow L).compress
    return 0
  | ["rename-guarded"] =>
    for r in RenameGuarded.Row.all do out.putStrLn (renameGuardedRow r).compress
    return 0
  | ["rename-reach"] =>
    for fs in RenameReach.table do out.putStrLn (renameReachRow fs).compress
    return 0
  | ["rename-selections"] =>
    for r in RenameSelections.Row.all do out.putStrLn (renameSelectionsRow r).compress
    return 0
  | ["rename-reserved"] =>
    for r in RenameReserved.Row.all do out.putStrLn (renameReservedRow r).compress
    return 0
  | ["shrink"] =>
    for i in Shrink.Input.table do out.putStrLn (shrinkRow i).compress
    return 0
  | ["shrink-judge"] =>
    for r in ShrinkClaim.table do out.putStrLn (shrinkJudgeRow r).compress
    return 0
  | ["shrink-ignore"] =>
    for d in ShrinkIgnore.table do out.putStrLn (shrinkIgnoreRow d).compress
    return 0
  | ["ignore-unseen"] =>
    for d in UnusedIgnoreUnseen.table do out.putStrLn (ignoreUnseenRow d).compress
    return 0
  | _ =>
    IO.eprintln ("usage: declscopemodel naming|boundary|scope|typefix|narrow|member|values|" ++
      "vocabulary|filter|unused|removal|ignore|surplus|rename-guarded|rename-reach|" ++
      "rename-selections|rename-reserved|shrink|shrink-judge|shrink-ignore|ignore-unseen")
    return 2
