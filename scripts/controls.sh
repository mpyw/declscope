#!/usr/bin/env bash
# Seeds known bugs one at a time and requires a check to catch each one.
# A check that still passes with its bug seeded proves nothing, so this
# fails when one does, or when a bug no longer applies to the code.
#
# It runs the analyzer's code, through the tests. Run it where that is
# allowed. It needs the Lean model built: cd proof && lake build.

set -uo pipefail
cd "$(dirname "$0")/.."

export DECLSCOPE_LEAN_MODEL="$PWD/proof/.lake/build/bin/declscopemodel"
failed=0

# DECLSCOPE_CONTROLS_SHARD=k/n runs only the controls whose place in this file
# is k modulo n, counting from 1, so n runs, one per k, run each control
# once. Each control edits a file in place, so shards run in parallel
# only in checkouts of their own, as CI's jobs are. Unset, all run.
shard=${DECLSCOPE_CONTROLS_SHARD:-1/1}
if ! [[ $shard =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || [ "${BASH_REMATCH[1]}" -gt "${BASH_REMATCH[2]}" ]; then
    echo "DECLSCOPE_CONTROLS_SHARD is $shard, not k/n with 1 <= k <= n, such as 2/4" >&2
    exit 2
fi
shard_k=${BASH_REMATCH[1]} shard_n=${BASH_REMATCH[2]}
place=0 ran=0
# DECLSCOPE_CONTROLS_FILTER, a bash regex, runs only the controls of the shard whose
# name, file, bug or command it matches, such as finding\.go|Main\.lean.
filter=${DECLSCOPE_CONTROLS_FILTER:-}

# control [--lean] <name> <file> <perl substitution> <command that must fail>
#
# With --lean, the bug is in the Lean model. declscopemodel is built with it,
# and the bug must still build, so that the command catches it, not lake
# build. Then declscopemodel is built again from the restored file, so that
# later controls run the real model.
control() {
    place=$((place + 1))
    if [ $(((place - 1) % shard_n + 1)) -ne "$shard_k" ]; then
        return
    fi
    if [ -n "$filter" ] && ! [[ "$*" =~ $filter ]]; then
        return
    fi
    ran=$((ran + 1))
    local lean=false
    if [ "$1" = --lean ]; then
        lean=true
        shift
    fi
    local name="$1" file="$2" subst="$3"
    shift 3
    if [ ! -f "$file" ]; then
        echo "BROKEN $name: no file $file"
        failed=1
        return
    fi
    local backup unmatched
    backup=$(mktemp)
    cp "$file" "$backup"
    unmatched=$(unmatched_clause "$file" "$subst")
    perl -0pi -e "$subst" "$file"
    if cmp -s "$file" "$backup"; then
        echo "INCONCLUSIVE $name: the bug no longer applies to $file"
        failed=1
    elif [ -n "$unmatched" ]; then
        echo "INCONCLUSIVE $name: part of the bug no longer applies to $file: $unmatched"
        failed=1
    elif $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build with the bug, so lake build catches it, not the check"
        failed=1
    elif "$@" >/dev/null 2>&1; then
        echo "MISSED $name: the check passed with the bug seeded"
        failed=1
    else
        echo "caught $name"
    fi
    cp "$backup" "$file"
    rm -f "$backup"
    if $lean && ! rebuild_lean; then
        echo "BROKEN $name: the Lean model doesn't build once $file is restored"
        failed=1
    fi
}

# unmatched_clause <file> <perl substitution> prints the first s/// of a substitution
# that changes nothing in the file. A bug of several clauses of which one has stopped
# matching is a weaker bug, and the check may catch it for another reason, or not.
unmatched_clause() {
    perl -0e '
        my ($file, $subst) = @ARGV;
        open my $fh, "<", $file or die "$file: $!";
        local $/;
        my $orig = <$fh>;
        for my $clause (split m{(?<=/); (?=s/)}, $subst) {
            my $text = $orig;
            eval "\$text =~ $clause; 1" or die "$clause: $@";
            if ($text eq $orig) {
                print $clause;
                last;
            }
        }
    ' "$1" "$2"
}

rebuild_lean() { (cd proof && lake build declscopemodel >/dev/null 2>&1); }

t_naming=(go test -tags leanmodel -count=1 -run TestNamingAgreesWithLean ./internal)
t_boundary=(go test -tags leanmodel -count=1 -run TestBoundaryOffAgreesWithLean ./internal)
t_scope=(go test -tags leanmodel -count=1 -run TestScopeAgreesWithLean ./internal)
t_typefix=(go test -tags leanmodel -count=1 -run TestTypeFixAgreesWithLean ./internal)
t_narrow=(go test -tags leanmodel -count=1 -run TestNarrowAgreesWithLean ./internal)
t_member=(go test -tags leanmodel -count=1 -run TestMemberFixAgreesWithLean ./internal)
t_values=(go test -tags leanmodel -count=1 -run TestValuesAgreeWithLean ./internal/config)
t_vocabulary=(go test -tags leanmodel -count=1 -run TestVocabularyAgreesWithLean ./internal/config)
t_filter=(go test -tags leanmodel -count=1 -run TestFilterAgreesWithLean ./internal/config)
t_unused=(go test -tags leanmodel -count=1 -run TestUnusedAgreesWithLean ./internal)
t_removal=(go test -tags leanmodel -count=1 -run TestRemovalAgreesWithLean ./internal)
t_ignore=(go test -tags leanmodel -count=1 -run TestUnusedIgnoreAgreesWithLean ./internal)
t_surplus=(go test -tags leanmodel -count=1 -run TestSurplusAgreesWithLean ./internal)
t_rename_guarded=(go test -tags leanmodel -count=1 -run TestRenameGuardedAgreesWithLean ./internal)
t_rename_reach=(go test -tags leanmodel -count=1 -run TestRenameReachAgreesWithLean ./internal)
t_rename_selections=(go test -tags leanmodel -count=1 -run TestRenameSelectionsAgreesWithLean ./internal)
t_rename_reserved=(go test -tags leanmodel -count=1 -run TestRenameReservedAgreesWithLean ./internal)
t_ignore_unseen=(go test -tags leanmodel -count=1 -run TestIgnoreUnseenAgreesWithLean ./internal)
t_shrink_ignore=(go test -tags leanmodel -count=1 -run TestShrinkIgnoreAgreesWithLean ./internal/shrink)
t_shrink=(go test -tags leanmodel -count=1 -run TestShrinkAgreesWithLean ./internal/shrink)
t_shrink_judge=(go test -tags leanmodel -count=1 -run TestShrinkJudgeAgreesWithLean ./internal/shrink)
t_whole_agree=(go test -tags leanmodel -count=1 -run TestWholeAgreesWithLean ./internal)
t_whole_fix=(go test -tags leanmodel -count=1 -run TestWholeFixSettles ./internal)
t_whole_relations=(go test -tags leanmodel -count=1 -run TestWholeRelations ./internal)

# The namespace count (namespacesForFinding). A test declaration counts every
# file, and a non-test one the non-test files alone: Naming.test_ignores_nonTestCount
# and Naming.nonTest_ignores_testFiles, and the rejected rules beside them.
control "a test declaration counts the non-test files alone (#443)" internal/finding.go \
    's/\tif f\.isTest\(\) \{\n\t\treturn c\.namespacesWithTests\n/\tif false \&\& f.isTest() {\n\t\treturn c.namespacesWithTests\n/' \
    "${t_naming[@]}"
control "a non-test declaration counts the test files" internal/finding.go \
    's/\t\treturn c\.namespacesWithTests\n\t\}\n\treturn c\.namespaces\n/\t\treturn c.namespacesWithTests\n\t}\n\treturn c.namespacesWithTests\n/' \
    "${t_naming[@]}"
control "ondemand applies with one namespace" internal/rule/mode.go \
    's/return namespaces > 1/return namespaces >= 1/' \
    "${t_naming[@]}"
# What the rule reaches (qualifyFindingReaches, CanPrefix, namedByToolchain).
control "the core namespace is reached" internal/finding.go \
    's/\tif t\.file\.core \{\n\t\treturn false\n\t\}\n\tswitch \{/\tif false \&\& t.file.core {\n\t\treturn false\n\t}\n\tswitch {/' \
    "${t_naming[@]}"
control "a member is reached" internal/finding.go \
    's/\tcase t\.contained:\n\t\treturn false\n/\tcase t.contained:\n/' \
    "${t_naming[@]}"
control "a method beside its type is reached" internal/finding.go \
    's/\t\tif !t\.foreignMethod\(\) \{\n\t\t\treturn false\n/\t\tif false \&\& !t.foreignMethod() {\n\t\t\treturn false\n/' \
    "${t_naming[@]}"
control "a method filed away from its type is not reached" internal/finding.go \
    's/\tcase t\.kind == kindMethod:\n\t\tif !t\.foreignMethod\(\) \{/\tcase t.kind == kindMethod:\n\t\tif true {/' \
    "${t_naming[@]}"
control "rules.naming.exported is not read" internal/finding.go \
    's/return !isExported\(t\.obj\.Name\(\)\) \|\| opts\.NameExported/return !isExported(t.obj.Name())/' \
    "${t_naming[@]}"
control "a namespace that can take no prefix is reached" internal/finding.go \
    's/\tif !namespace\.CanPrefix\(t\.file\.ns\) \{\n\t\treturn false\n/\tif false \&\& !namespace.CanPrefix(t.file.ns) {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "a name the toolchain finds is reached" internal/finding.go \
    's/\treturn !t\.namedByToolchain\(pass\.Pkg\)\n/\treturn pass != nil\n/' \
    "${t_naming[@]}"
# What carries the namespace (qualifyFindingFires): Naming.prefix_rule_rejected.
control "the namespace must lead the name" internal/finding.go \
    's/\tif namespace\.Contains\(name, t\.file\.ns\) \{\n\t\treturn false\n/\tif strings.HasPrefix(strings.ToLower(name), strings.ToLower(t.file.ns)) {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "the vocabulary is not read" internal/finding.go \
    's/\treturn !slices\.ContainsFunc\(opts\.Vocabulary\[namespace\.Key\(t\.file\.ns\)\], /\treturn true || !slices.ContainsFunc(opts.Vocabulary[namespace.Key(t.file.ns)], /' \
    "${t_naming[@]}"
# The switches: each gate reads its own and no other. Naming.fixSwitch_reads_only_fixOffered,
# BoundaryOff.surplus_ignores_boundaryOff and BoundaryOff.boundary_ignores_surplusOff.
control "the report reads rules.naming.fix" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.NamingFix {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.boundary: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Boundary.Reports() {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.surplus: off silences the naming rule" internal/finding.go \
    's/\tif !c\.qualifyFindingApplies\(pass, opts, t\) \{\n\t\treturn false\n/\tif !c.qualifyFindingApplies(pass, opts, t) || !opts.Surplus.Reports() {\n\t\treturn false\n/' \
    "${t_naming[@]}"
control "rules.boundary: off silences surplus" internal/surplus.go \
    's/\tif !opts\.Surplus\.Reports\(\) \{\n\t\treturn token\.NoPos, "", false/\tif !opts.Surplus.Reports() || !opts.Boundary.Reports() {\n\t\treturn token.NoPos, "", false/' \
    "${t_boundary[@]}"
control "rules.surplus: off silences boundary" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return opts.Boundary.Reports() \&\& opts.Surplus.Reports() \&\& t.scope == scope.Private \&\& len(c.crossings(t)) > 0/' \
    "${t_boundary[@]}"
control "rules.boundary: off is not read" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return t.scope == scope.Private \&\& len(c.crossings(t)) > 0/' \
    "${t_boundary[@]}"
control "a use from the same namespace crosses" internal/finding.go \
    's/return opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && len\(c\.crossings\(t\)\) > 0/return opts.Boundary.Reports() \&\& t.scope == scope.Private \&\& len(c.refs[t.obj]) > 0/' \
    "${t_boundary[@]}"

# The proofs hold for any table Main.lean prints, so only the differential
# tests see a bug in it.
control --lean "the Lean table drops the inputs of test files" proof/Main.lean \
    's/for i in Naming\.Input\.all do out\.putStrLn/for i in Naming.Input.all.filter (!·.inTestFile) do out.putStrLn/' \
    "${t_naming[@]}"
control --lean "the Lean table prints the report as the denominator" proof/Main.lean \
    's/\("fires", toJson i\.fires\)/("fires", toJson i.applies)/' \
    "${t_naming[@]}"
control --lean "the Lean table prints the boundary report with boundary on" proof/Main.lean \
    's/\("boundaryFires", toJson i\.boundaryFires\)/("boundaryFires", toJson { i with boundaryOff := false }.boundaryFires)/' \
    "${t_boundary[@]}"
# A bug in the model that a theorem pins fails lake build before any test runs.
control "the Lean port counts the non-test files for every declaration" proof/Declscope/Naming.lean \
    's/def Input\.many \(i : Input\) : Bool := if i\.inTestFile then i\.manyWithTests else i\.manyNonTest/def Input.many (i : Input) : Bool := i.manyNonTest/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port silences surplus while boundary is off" proof/Declscope/BoundaryOff.lean \
    's/def Input\.surplusFires \(i : Input\) : Bool := !i\.surplusOff && i\.surplusJudged/def Input.surplusFires (i : Input) : Bool := !i.surplusOff \&\& !i.boundaryOff \&\& i.surplusJudged/' \
    bash -c 'cd proof && lake build Declscope'

# Scope resolution (bindAtScopeSite, Decl.Merge, isInertScopeSite):
# Scope.Input.scope, boundAt and decided.
control "the file outranks the container" internal/scopesite.go \
    's/chain := \[\]directive\.Decl\{dir, dir\.BeneathScope\(\), container, container\.BeneathScope\(\), file\}/chain := []directive.Decl{dir, dir.BeneathScope(), file, container, container.BeneathScope()}/' \
    "${t_scope[@]}"
control "a spec's own directive does not replace its block's" internal/directive/directive.go \
    's/\tif inner\.HasScope \{\n\t\tif d\.HasScope \{/\tif inner.HasScope \&\& !d.HasScope {\n\t\tif d.HasScope {/' \
    "${t_scope[@]}"
control "a type's directive is named as the member's own" internal/scopesite.go \
    's/levels := \[\]boundLevel\{boundAtDecl, boundAtDecl, boundAtContainer, boundAtContainer, boundAtFile\}/levels := []boundLevel{boundAtDecl, boundAtDecl, boundAtDecl, boundAtContainer, boundAtFile}/' \
    "${t_scope[@]}"
control "exportedness does not fix the scope a directive is judged against" internal/scopesite.go \
    's/\tif isExported\(name\) \{\n\t\treturn scope\.Shared, true\n/\tif isExported(name) {\n\t\treturn scope.Shared, false\n/' \
    "${t_scope[@]}"
# The boundary fix (boundaryFindingFixOffered, unboundAtScopeSite): Scope.Run.typeFixOffered,
# Scope.fix_settles_and_binds, Scope.stated_level_fix_rejected and
# Scope.unbound_guard_rejected.
control "the boundary fix is offered where a level stated the scope" internal/finding.go \
    's/\tif t\.boundAt != boundAtDefault \{\n\t\treturn false\n/\tif false \&\& t.boundAt != boundAtDefault {\n\t\treturn false\n/' \
    "${t_typefix[@]}"
control "a type's fix is offered over a member's own shared" internal/finding.go \
    's/return t\.kind != kindType \|\| !c\.unboundAtScopeSite\(opts, t, scope\.Shared\)/return t.kind != kindType || len(c.targets) >= 0/' \
    "${t_typefix[@]}"
control "a member's directive that decides nothing withholds the type's fix" internal/scopesite.go \
    's/m\.boundAt == boundAtDecl && m\.decided && m\.scope == to/m.boundAt == boundAtDecl \&\& m.scope == to/' \
    "${t_typefix[@]}"
control "rules.unused: off withholds the type's fix" internal/scopesite.go \
    's/\tif !opts\.Unused\.Reports\(\) \{\n\t\treturn false\n\t\}\n\treturn slices\.ContainsFunc\(c\.targets/\tif false \&\& !opts.Unused.Reports() {\n\t\treturn false\n\t}\n\treturn slices.ContainsFunc(c.targets/' \
    "${t_typefix[@]}"
# The member's own fix (subsumedByReport): Scope.Run.memberGate,
# Scope.unsubsumed_rule_rejected and Scope.undeferred_partial_rule_rejected.
control "a member is fixed beside its widened type" internal/report.go \
    's/\tif widened\[t\.ownerObj\] \{/\tif false \&\& widened[t.ownerObj] {/' \
    "${t_member[@]}"
control "the partial pass fixes a member of a type the default left private" internal/report.go \
    's/owner\.boundAt == boundAtDefault && c\.unseen\(pass\)\.all/owner.boundAt == boundAtDefault \&\& c.unseen(pass).all \&\& false/' \
    "${t_member[@]}"
# The narrowing (surplusNarrowedByTypeFix): Scope.Run.narrowable and
# Scope.no_new_strict_surplus.
control "loose surplus narrows a type's members" internal/surplus.go \
    's/if !opts\.Surplus\.ReportsDeclarations\(\) \|\| opts\.Unexported != scope\.Private \{/if !opts.Surplus.Reports() || opts.Unexported != scope.Private {/' \
    "${t_narrow[@]}"
control "a pass that cannot read every file narrows" internal/surplus.go \
    's/\tif s\.blind \{\n\t\treturn nil\n\t\}\n\tif c\.surplusMembers == nil \{/\tif false \&\& s.blind {\n\t\treturn nil\n\t}\n\tif c.surplusMembers == nil {/' \
    "${t_narrow[@]}"
control "an exported member is narrowed" internal/surplus.go \
    's/return !isExported\(t\.obj\.Name\(\)\) && t\.boundAt == boundAtDefault &&/return t.boundAt == boundAtDefault \&\&/' \
    "${t_narrow[@]}"
control "an ignore of surplus does not excuse a member" internal/surplus.go \
    's/!s\.reachesOutside\(c, t\) && !c\.ignoreWouldSilence\(t, rule\.Surplus\)/!s.reachesOutside(c, t) \&\& !c.ignoreWouldSilence(t, rule.Boundary)/' \
    "${t_narrow[@]}"
control "a member is narrowed beside an excused name on its line" internal/surplus.go \
    's/if !slices\.ContainsFunc\(names, func\(t \*target\) bool \{ return !wide\(t\) \}\) \{/if wide(names[0]) {/' \
    "${t_narrow[@]}"
# What Main.lean prints of the scope tables.
control --lean "the Lean table prints the scope under a private default" proof/Main.lean \
    's/\("scope", toJson i\.scope\.name\),\n    \("boundAt"/("scope", toJson (i.withDefault .«private»).scope.name),\n    ("boundAt"/' \
    "${t_scope[@]}"
control --lean "the Lean table prints the full pass's narrowing for the partial pass" proof/Main.lean \
    's/\("narrowed", toJson \(r\.narrowable p m\)\)/("narrowed", toJson (r.narrowable .full m))/' \
    "${t_narrow[@]}"
# The guards of the run, in the Lean port.
control "the Lean port fixes a member beside its widened type" proof/Declscope/Scope.lean \
    's/!\(widened \|\| p == \.«partial» && /!(p == .«partial» \&\& /' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port's partial pass fixes a member of a type it cannot see widened" proof/Declscope/Scope.lean \
    's/!\(widened \|\| p == \.«partial» && r\.typeInput\.scope == \.«private» &&\n      r\.typeInput\.boundAt\.isNone\)/!widened/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port widens a type over a member's own shared" proof/Declscope/Scope.lean \
    's/def Run\.typeFixOffered \(r : Run\) : Bool := \(r\.typeInput\)\.boundAt\.isNone && !r\.unbinds/def Run.typeFixOffered (r : Run) : Bool := (r.typeInput).boundAt.isNone/' \
    bash -c 'cd proof && lake build Declscope'

# The chain of config files (resolve, File.Apply, FindChain): Config.pick and
# Config.vocabulary, and the rejected rules beside them.
control "a file that leaves qualify unset resets it" internal/config/config.go \
    's/\t\topts\.Qualify = m\n\t\}\n/\t\topts.Qualify = m\n\t} else {\n\t\topts.Qualify = rule.QualifyModeNever\n\t}\n/' \
    "${t_values[@]}"
control "the nearest config file is applied first" internal/config/config.go \
    's/\tslices\.Reverse\(found\)\n//' \
    "${t_values[@]}"
control "an empty vocabulary list clears the words (#435)" internal/config/config.go \
    's/\t\t\tif len\(words\) > 0 \{\n\t\t\t\tmerged\[key\] = words/\t\t\tif true {\n\t\t\t\tmerged[key] = words/' \
    "${t_vocabulary[@]}"
control "a nearer vocabulary replaces the whole map" internal/config/config.go \
    's/\t\tmaps\.Copy\(merged, opts\.Vocabulary\)\n//' \
    "${t_vocabulary[@]}"
control "a vocabulary key is not read as its namespace (#437)" internal/config/config.go \
    's/key := namespace\.Key\(written\)/key, _ := written, namespace.Key(written)/' \
    "${t_vocabulary[@]}"
# The filter down the chain (File.Apply, Options.Skips, filterMatches):
# Filter.chain_is_each_level and the rejected rules beside it.
control "a nearer only replaces the one above" internal/config/config.go \
    's/opts\.Only = append\(opts\.Only, patternsIn\(f\.Filter\.Only, base\)\)/opts.Only = [][]internal.FilterPattern{patternsIn(f.Filter.Only, base)}/' \
    "${t_filter[@]}"
control "a nearer omit replaces the ones above" internal/config/config.go \
    's/opts\.Omit = append\(opts\.Omit, patternsIn\(f\.Filter\.Omit, base\)\.\.\.\)/opts.Omit = patternsIn(f.Filter.Omit, base)/' \
    "${t_filter[@]}"
control "an empty only matches nothing" internal/config/config.go \
    's/\tif len\(f\.Filter\.Only\) > 0 \{/\tif true {/' \
    "${t_filter[@]}"
control "a list matches through its first pattern alone" internal/filter.go \
    's/\tfor _, m := range ms \{\n\t\tif m\.match\(path\) \{/\tfor _, m := range ms[:min(1, len(ms))] {\n\t\tif m.match(path) {/' \
    "${t_filter[@]}"
# The filter report's blame (CancelledAbove, NearestOnly):
# Filter.cancelled_blames_an_only_above.
control "the filter report counts a path an omit removes" internal/options.go \
    's/\t\t!filterMatches\(o\.omitRE, path\) && o\.Skips\(path\)/\t\to.Skips(path)/' \
    "${t_filter[@]}"
control "the filter report reads the outermost only" internal/options.go \
    's/filterMatches\(o\.onlyRE\[len\(o\.onlyRE\)-1\], path\)/filterMatches(o.onlyRE[0], path)/' \
    "${t_filter[@]}"
control "the filter report names the outermost only" internal/options.go \
    's/group := o\.Only\[len\(o\.Only\)-1\]/group := o.Only[0]/' \
    "${t_filter[@]}"
# What Main.lean prints of the config tables.
control --lean "the Lean table prints the outermost stating file's value" proof/Main.lean \
    's/\("value", toJson \(Config\.pick c \.builtin\)\.name\)/("value", toJson (Config.pick c.reverse .builtin).name)/' \
    "${t_values[@]}"
control --lean "the Lean table prints the report for every skipped path" proof/Main.lean \
    's/\("cancelled", toJson \(Filter\.resolve c\)\.cancelledAbove\)/("cancelled", toJson (Filter.resolve c).skips)/' \
    "${t_filter[@]}"
# The merge rules, in the Lean port.
control "the Lean port lets an empty vocabulary list clear the words" proof/Declscope/Config.lean \
    's/\| some \(w :: ws\) => w :: ws\n    \| _ => words n/| some ws => ws\n    | none => words n/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port adds a group for an empty only" proof/Declscope/Filter.lean \
    's/\{ only := if l\.only\.isEmpty then o\.only else o\.only \+\+ \[l\.only\],/{ only := o.only ++ [l.only],/' \
    bash -c 'cd proof && lake build Declscope'

# The unused rule on a scope directive (judgeAtScopeSite, reportUnusedScopeSites):
# Unused.Site.unused, and the deletion strict offers (scopesiteRemovals.decide):
# Unused.Layout.offers, Unused.stuck_outer_rule_rejected and
# Surplus.restated_outer_rule_rejected.
control "strict judges only the declarations that take the directive" internal/scopesite.go \
    's/\t\tif d\.Scope != outer \{/\t\tif first == nil \&\& d.Scope != outer {/' \
    "${t_unused[@]}"
control "strict reports no redundant directive" internal/scopesite.go \
    's/unused := func\(s \*scopeSite\) bool \{ return !s\.bound \|\| strict && s\.redundant\(\) \}/unused := func(s *scopeSite) bool { return !s.bound }/' \
    "${t_unused[@]}"
control "the deletion ignores a reported outer directive it would hand a declaration" internal/scopesite.go \
    's/\t\tif ok && r\.unused\(outer\) && !r\.fixable\(outer\) \{/\t\tif false \&\& ok \&\& r.unused(outer) \&\& !r.fixable(outer) {/' \
    "${t_unused[@]}"
control "the deletion hands a declaration to a shared directive surplus judges" internal/scopesite.go \
    's/\tif surplusReads && s\.restatesOuter \{/\tif false \&\& surplusReads \&\& s.restatesOuter {/' \
    "${t_unused[@]}"
# The guards of the deletion that read uses: Unused.Removal.offered,
# Unused.fix_moves_no_boundary_report and the rejected rules beside it.
control "the deletion moves a boundary report" internal/scopesite.go \
    's/\t\tif r\.opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && r\.crosses\(t\) \{/\t\tif false \&\& r.opts.Boundary.Reports() \&\& t.scope == scope.Private \&\& r.crosses(t) {/' \
    "${t_removal[@]}"
control "rules.boundary: off still withholds the deletion" internal/scopesite.go \
    's/\t\tif r\.opts\.Boundary\.Reports\(\) && t\.scope == scope\.Private && r\.crosses\(t\) \{/\t\tif t.scope == scope.Private \&\& r.crosses(t) {/' \
    "${t_removal[@]}"
control "a name in a file the build excludes is not a crossing to the deletion" internal/scopesite.go \
    's/\tif r\.c\.mayCrossUnseen\(r\.pass, t\) \{\n\t\treturn true\n\t\}\n//' \
    "${t_removal[@]}"
control "a pass that cannot read every file offers the deletion" internal/scopesite.go \
    's/\tif r\.c\.unseen\(r\.pass\)\.all \{\n\t\treturn false/\tif false \&\& r.c.unseen(r.pass).all {\n\t\treturn false/' \
    "${t_removal[@]}"
control "the deletion hands a field to its widened type" internal/scopesite.go \
    's/\t\tif t\.contained && r\.widened\[t\.ownerObj\] && s\.dir\.Scope == scope\.Private \{/\t\tif false \&\& t.contained \&\& r.widened[t.ownerObj] \&\& s.dir.Scope == scope.Private {/' \
    "${t_removal[@]}"
control "a widened type withholds the deletion of a field's //declscope:shared" internal/scopesite.go \
    's/\t\tif t\.contained && r\.widened\[t\.ownerObj\] && s\.dir\.Scope == scope\.Private \{/\t\tif t.contained \&\& r.widened[t.ownerObj] {/' \
    "${t_removal[@]}"
control "the deletion leaves an ignore of surplus answering nothing" internal/scopesite.go \
    's/\t\tif surplusReads && r\.c\.ignoreWouldSilence\(t, rule\.Surplus\) \{/\t\tif false \&\& surplusReads \&\& r.c.ignoreWouldSilence(t, rule.Surplus) {/' \
    "${t_removal[@]}"
# The unused rule on an ignore (reportUnusedIgnores, silencedByFileIgnore):
# UnusedIgnore.reported and the rejected rules beside it.
control "a bare ignore answers its sibling" internal/ignore.go \
    's/if ig\.Pos != s\.ig\.Pos && slices\.Contains\(ig\.Rules, rule\.Unused\) \{/if ig.Pos != s.ig.Pos \&\& ig.Covers(rule.Unused) {/' \
    "${t_ignore[@]}"
control "an ignore naming unused answers its own report" internal/ignore.go \
    's/if ig\.Pos != s\.ig\.Pos && slices\.Contains\(ig\.Rules, rule\.Unused\) \{/if slices.Contains(ig.Rules, rule.Unused) {/' \
    "${t_ignore[@]}"
control "a file-level ignore answers its own report" internal/ignore.go \
    's/\t\tif ig\.Pos != p\.Pos && ig\.Covers\(p\.Rule\) \{/\t\tif ig.Covers(p.Rule) {/' \
    "${t_ignore[@]}"
control "an ignore that answers another is still reported" internal/ignore.go \
    's/\t\tif s\.used \|\| bySibling\[s\] \{/\t\tif bySibling[s] {/' \
    "${t_ignore[@]}"
# surplus (computeSurplus, computeSurplusDeclarations, surplusEnclosed):
# Surplus.looseFires, Surplus.strictFires, Surplus.Layout.fix and the theorems
# beside them.
control "an exported declaration keeps no directive alive" internal/surplus.go \
    's/return isExported\(t\.obj\.Name\(\)\) \|\| s\.reachesOutside\(c, t\) \}\) \{/return s.reachesOutside(c, t) }) {/' \
    "${t_surplus[@]}"
control "strict reports a declaration another namespace reaches" internal/surplus.go \
    's/\t\t\t!s\.reachesOutside\(c, t\) && !t\.namedByToolchain\(pass\.Pkg\)/\t\t\t!t.namedByToolchain(pass.Pkg)/' \
    "${t_surplus[@]}"
control "strict reports under a directive loose reports" internal/surplus.go \
    's/return surplusEnclosed\(opts, t\) && !s\.fired\[t\.boundBy\.ScopePos\] &&/return surplusEnclosed(opts, t) \&\&/' \
    "${t_surplus[@]}"
control "strict judges under the shared default" internal/surplus.go \
    's/t\.scope != scope\.Shared \|\| opts\.Unexported != scope\.Private \{/t.scope != scope.Shared {/' \
    "${t_surplus[@]}"
control "a pass that cannot read every file judges surplus" internal/surplus.go \
    's/\tif !c\.surplusSeesEveryFile\(pass\) \{/\tif false \&\& !c.surplusSeesEveryFile(pass) {/' \
    "${t_surplus[@]}"
control "the narrowing may leave the directive binding nothing" internal/surplus.go \
    's/fixed := boundAfter\[pos\] \|\| !boundBefore\[pos\] && !reworded\[pos\]/fixed := true/' \
    "${t_surplus[@]}"
control "a narrowing that rewords the unused report is offered" internal/surplus.go \
    's/fixed := boundAfter\[pos\] \|\| !boundBefore\[pos\] && !reworded\[pos\]/fixed := boundAfter[pos] || !boundBefore[pos]/' \
    "${t_surplus[@]}"
# What Main.lean prints of these tables.
control --lean "the Lean table prints the report as the fix" proof/Main.lean \
    's/\| some \(u, f\) => Json\.mkObj \[\("unused", toJson u\), \("fix", toJson f\)\]/| some (u, f) => Json.mkObj [("unused", toJson u), ("fix", toJson (u || f))]/' \
    "${t_unused[@]}"
control --lean "the Lean table prints the full pass's deletion for the partial pass" proof/Main.lean \
    's/\("partial", toJson \(g\.removal\.offered \.«partial»\)\)/("partial", toJson (g.removal.offered .full))/' \
    "${t_removal[@]}"
control --lean "the Lean table prints no file-level ignore reported" proof/Main.lean \
    's/\("fileLevel", ignoresJson F\.fileLevel F\.fileVerdicts\)/("fileLevel", ignoresJson F.fileLevel (F.fileLevel.map fun _ => false))/' \
    "${t_ignore[@]}"
control --lean "the Lean table prints the fix as the strict finding" proof/Main.lean \
    's/\("strict", toJson \(L\.strict x\)\)/("strict", toJson (L.fix x))/' \
    "${t_surplus[@]}"
# The rename guards (safeToRename, selectionsFree, renameFix). Pkg.Scope().Lookup
# and types.Universe.Lookup have no control: the lookup at the declaration's own
# ident finds the same names (RenameGuarded.declaration_site_covers), so
# dropping either changes no verdict.
control "the lookup at each ident of the declaration is dropped" internal/rename.go \
    's/if _, obj := inner\.LookupParent\(newName, id\.Pos\(\)\); obj != nil \{/if _, obj := inner.LookupParent(newName, id.Pos()); false \&\& obj != nil {/' \
    "${t_rename_guarded[@]}"
control "an import in a file without a reference is not checked" internal/rename.go \
    's/if renameBoundByImport\(pass\.Pkg\.Scope\(\), newName\) \{/if false \&\& renameBoundByImport(pass.Pkg.Scope(), newName) {/' \
    "${t_rename_guarded[@]}"
control "a reference in a generated file is not checked" internal/rename.go \
    's/if rs\.usedOutside\(pass, c\)\[t\.obj\] \{/if false \&\& rs.usedOutside(pass, c)[t.obj] {/' \
    "${t_rename_reach[@]}"
control "a directive in a file of the pass is not checked" internal/rename.go \
    's/if c\.linknamed\(pass\)\[t\.obj\.Name\(\)\] \{/if false \&\& c.linknamed(pass)[t.obj.Name()] {/' \
    "${t_rename_reach[@]}"
control "a non-Go file is not checked" internal/rename.go \
    's/if c\.unseen\(pass\)\.nonGo \{/if false \&\& c.unseen(pass).nonGo {/' \
    "${t_rename_reach[@]}"
control "an unseen test file is not checked" internal/rename.go \
    's/\tif u\.all \{\n\t\treturn false/\tif false \&\& u.all {\n\t\treturn false/' \
    "${t_rename_reach[@]}"
control "an excluded file that spells the old name is not checked" internal/rename.go \
    's/return !u\.names\[t\.obj\.Name\(\)\] \&\& !u\.names\[newName\]/return !u.names[newName]/' \
    "${t_rename_reach[@]}"
control "an excluded file that spells the new name is not checked" internal/rename.go \
    's/return !u\.names\[t\.obj\.Name\(\)\] \&\& !u\.names\[newName\] \&\&/return !u.names[t.obj.Name()] \&\&/' \
    "${t_rename_reach[@]}"
control "a directive in an excluded file is not checked" internal/rename.go \
    's/ \&\& !u\.linknamed\[t\.obj\.Name\(\)\]\n/\n/' \
    "${t_rename_reach[@]}"
control "a method's rename ignores an interface asking for the old name" internal/rename.go \
    's/if rs\.asked\[obj\.Name\(\)\] \|\| rs\.asked\[newName\] \|\| owner == nil/if rs.asked[newName] || owner == nil/' \
    "${t_rename_selections[@]}"
control "a method's rename ignores an interface asking for the new name" internal/rename.go \
    's/if rs\.asked\[obj\.Name\(\)\] \|\| rs\.asked\[newName\] \|\| owner == nil/if rs.asked[obj.Name()] || owner == nil/' \
    "${t_rename_selections[@]}"
control "a method's receiver is not asked for the new name" internal/rename.go \
    's/ \|\| owner == nil \|\| rs\.selects\(owner, pass\.Pkg, newName\) \{/ || owner == nil {/' \
    "${t_rename_selections[@]}"
control "the types that hold the member are not asked for the new name" internal/rename.go \
    's/\t\tif rs\.selects\(typ, pass\.Pkg, newName\) \{/\t\tif false \&\& rs.selects(typ, pass.Pkg, newName) {/' \
    "${t_rename_selections[@]}"
control "an embedded type's rename ignores an interface asking for the old name" internal/rename.go \
    's/if len\(holders\) > 0 \&\& rs\.asked\[obj\.Name\(\)\] \{/if false \&\& len(holders) > 0 \&\& rs.asked[obj.Name()] {/' \
    "${t_rename_selections[@]}"
control "a name another fix claimed is not checked" internal/rename.go \
    's/if rs\.reserved\[newName\] \{/if false \&\& rs.reserved[newName] {/' \
    "${t_rename_reserved[@]}"
control "a fix does not claim its name" internal/rename.go \
    's/\tc\.reserveForRename\(newName\)\n//' \
    "${t_rename_reserved[@]}"
# What Main.lean prints of the rename tables.
control --lean "the Lean table prints the scope guard without the locals" proof/Main.lean \
    's/\("offered", toJson r\.verdict\)\]\n\ndef Declscope\.RenameReach/("offered", toJson (RenameGuarded.guardBy ⟨false, true, true, true⟩ r.pkg .old .new r.sites))]\n\ndef Declscope.RenameReach/' \
    "${t_rename_guarded[@]}"
control --lean "the Lean table withholds every rename beside an excluded file" proof/Main.lean \
    's/\("offered", toJson \(RenameReach\.guard fs\)\)/("offered", toJson (RenameReach.guardWith .buildExcluded (fun _ => false) fs))/' \
    "${t_rename_reach[@]}"
control --lean "the Lean table prints the method guard without the new name's interface" proof/Main.lean \
    's/\("asksNew", toJson r\.asksNew\),\n    \("offered", toJson r\.verdict\)/("asksNew", toJson r.asksNew),\n    ("offered", toJson (RenameSelections.guardWithout .askedNew r.kind r.asked .old .new r.holders))/' \
    "${t_rename_selections[@]}"
control --lean "the Lean table prints each first name as taken" proof/Main.lean \
    's/\("names", Json\.arr \(r\.names\.map fun w/("names", Json.arr ([r.first.1, r.first.2, .c].map fun w/' \
    "${t_rename_reserved[@]}"
# An ignore beside a file the pass cannot read (ignoreMayCrossUnseen,
# mayCrossUnseen, surplusBlindOnlyToExcluded): UnusedIgnoreUnseen.unused and
# UnusedIgnoreUnseen.each_guard_needed. The owner's name is dropped with the
# literal holders: Sets.Literal holds the struct itself, so either alone
# changes no verdict.
control "a left-out file that writes the declaration's name keeps no ignore" internal/subject.go \
    's/\tif names\[t\.obj\.Name\(\)\] \{\n\t\treturn true\n\t\}\n//' \
    "${t_ignore_unseen[@]}"
control "a left-out file that writes a field's type name keeps no ignore" internal/subject.go \
    's/\tif names\[t\.ownerObj\.Name\(\)\] \{\n\t\treturn true\n\t\}\n//; s/holders, _ := c\.typeSets\.Literal\(tn\.Type\(\)\)/var holders []types.Type/' \
    "${t_ignore_unseen[@]}"
control "a left-out file that writes a container of a field's struct keeps no ignore" internal/subject.go \
    's/\t\t\tholders = append\(holders, elided\.\.\.\)/\t\t\t_ = elided/' \
    "${t_ignore_unseen[@]}"
control "a left-out file keeps no ignore of surplus" internal/surplus.go \
    's/return len\(c\.unseen\(pass\)\.names\) > 0 && c\.surplusSeesAllButExcluded\(pass\)/return false/' \
    "${t_ignore_unseen[@]}"
control "a left-out file keeps an ignore of a rule judged on the declaration" internal/ignore.go \
    's/\tif !s\.ig\.Covers\(rule\.Boundary\) \{\n\t\treturn false/\tif false \&\& !s.ig.Covers(rule.Boundary) {\n\t\treturn false/' \
    "${t_ignore_unseen[@]}"
# declscope shrink's ignore in every build configuration (judge, usedOutside,
# neededWithoutConstrained, carrierRoots): ShrinkIgnore.unused,
# ShrinkIgnore.reported and ShrinkIgnore.each_guard_needed.
control "shrink keeps no ignore a left-out file may need" internal/shrink/shrink.go \
    's/\t\t\tif r\.neededWithoutConstrained\(c\) \{/\t\t\tif false \&\& r.neededWithoutConstrained(c) {/' \
    "${t_shrink_ignore[@]}"
control "shrink keeps the ignore of a declaration other than a member" internal/shrink/shrink.go \
    's/\tif !r\.usedImplicitly\(c\) \|\| r\.ev\.everywhere\[c\.key\] \{/\tif r.ev.everywhere[c.key] {/' \
    "${t_shrink_ignore[@]}"
control "shrink keeps an ignore beside a name every configuration reads" internal/shrink/shrink.go \
    's/\tif !r\.usedImplicitly\(c\) \|\| r\.ev\.everywhere\[c\.key\] \{/\tif !r.usedImplicitly(c) {/' \
    "${t_shrink_ignore[@]}"
control "shrink keeps an ignore where no constrained file reaches the package" internal/shrink/shrink.go \
    's/\t\tr\.constrainedNear\[path\] = near\n\t\}\n\treturn near\n/\t\tr.constrainedNear[path] = near\n\t}\n\treturn true\n/' \
    "${t_shrink_ignore[@]}"
control "shrink reads no pkg.Name in a left-out file" internal/shrink/shrink.go \
    's/func\(\) bool \{ return !c\.kind\.member\(\) && r\.exclusionsOf\(c\.pkg\)\.qualifies\(c\) \},/func() bool { return false },/' \
    "${t_shrink_ignore[@]}"
control "shrink reads no carrier in a left-out file" internal/shrink/shrink.go \
    's/ \|\| atScope && near\.writes\(p, obj\.Name\(\)\)/ || atScope \&\& false \&\& near.writes(p, obj.Name())/' \
    "${t_shrink_ignore[@]}"
# declscope shrink's verdict on one declaration (usedOutside, withheld, skip):
# Shrink.Input.report and Shrink.Input.fix, and the rejected rules beside them.
control "shrink reads no static interface satisfaction" internal/shrink/shrink.go \
    's/func\(\) bool \{ return ev\.satisfied\[key\] \},/func() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink reads no value an importable package hands out" internal/shrink/shrink.go \
    's/func\(\) bool \{ return ev\.exposed\[key\] \},/func() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink reads no escape into an interface" internal/shrink/shrink.go \
    's/\t\tfunc\(\) bool \{ return ev\.escaped\[key\] \},\n\t\tfunc\(\) bool \{ return c\.kind == kindMethod && ev\.escaped\[keyOf\(r\.mod\.Fset, c\.owner\)\] \},/\t\tfunc() bool { return false },/' \
    "${t_shrink[@]}"
control "shrink fixes what a left-out file of another package may use" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.exclusionsOf\(c\.pkg\)\.mayUse\(c, r\.usedImplicitly\) \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what a left-out file of its package names" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.exclusionsOf\(c\.pkg\)\.ownWrites\(c\.obj\.Name\(\)\) \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what a generated file names" internal/shrink/shrink.go \
    's/func\(\) bool \{ return r\.ev\.generated\[c\.key\] \}/func() bool { return false }/' \
    "${t_shrink[@]}"
control "shrink fixes what only external tests use" internal/shrink/shrink.go \
    's/v\.f\.TestOnly, v\.base = true, "external tests use it"/v.f.TestOnly = true/' \
    "${t_shrink[@]}"
control "shrink judges package main" internal/shrink/shrink.go \
    's/\tcase p\.Name == "main":\n\t\t\/\/ -buildmode=plugin looks exported symbols of main up by name\.\n\t\treturn "package main"\n//' \
    "${t_shrink[@]}"
control "shrink judges a package with non-Go files" internal/shrink/shrink.go \
    's/case len\(p\.OtherFiles\) > 0 \|\| slices\.ContainsFunc/case slices.ContainsFunc/' \
    "${t_shrink[@]}"
control "shrink renames onto a name the package declares" internal/shrink/rename.go \
    's/\t\tif !renamePackageFree\(variants, r\.ev\.sites\[c\.key\], newName\) \{/\t\tif false \&\& !renamePackageFree(variants, r.ev.sites[c.key], newName) {/' \
    "${t_shrink[@]}"
control "shrink renames onto a name the type declares" internal/shrink/rename.go \
    's/\t\tif !renameMemberFree\(r\.mod, facts, c, held, newName\) \{/\t\tif false \&\& !renameMemberFree(r.mod, facts, c, held, newName) {/' \
    "${t_shrink[@]}"
# declscope shrink's judgment of a package over two runs (settle, typesCarried,
# judgeSets, the claims): ShrinkClaim.Row.judge, ShrinkSettle's settle_closed and
# sets_stay_whole, and ShrinkClaim's rejected rules.
control "settling marks no type an API used outside carries" internal/shrink/shrink.go \
    's/\t\t\tcase carried\[v\.c\.key\]:/\t\t\tcase false \&\& carried[v.c.key]:/' \
    "${t_shrink_judge[@]}"
control "settling keeps no type an export that keeps its name hands out" internal/shrink/shrink.go \
    's/\t\t\tcase kept\[v\.c\.key\] && v\.fixable\(\):/\t\t\tcase false \&\& kept[v.c.key] \&\& v.fixable():/' \
    "${t_shrink_judge[@]}"
control "settling leaves a value of a used type fixed" internal/shrink/shrink.go \
    's/\t\t\tcase byKey\[keyOf\(r\.mod\.Fset, v\.c\.set\.typ\)\]\.used:/\t\t\tcase false \&\& byKey[keyOf(r.mod.Fset, v.c.set.typ)].used:/' \
    "${t_shrink_judge[@]}"
control "settling splits a const set" internal/shrink/shrink.go \
    's/\t\t\tcase held\[v\.c\.set\] && v\.fixable\(\):/\t\t\tcase false \&\& held[v.c.set] \&\& v.fixable():/' \
    "${t_shrink_judge[@]}"
control "settling follows a member the run unexports" internal/shrink/shrink.go \
    's/follow := func\(o types\.Object\) bool \{ return !fixed\[keyOf\(fset, o\)\] \}/follow := func(o types.Object) bool { return true }/' \
    "${t_shrink_judge[@]}"
control "settling counts a fixed root as keeping its name" internal/shrink/shrink.go \
    's/\t\tcase fixed\[keyOf\(fset, root\.obj\)\]:/\t\tcase false \&\& fixed[keyOf(fset, root.obj)]:/' \
    "${t_shrink_judge[@]}"
control "the claims never release a loser" internal/shrink/shrink.go \
    's/\t\t\treturn v\.lost && !first\[v\] && claims\.free\(v\.plan\)/\t\t\treturn false \&\& v.lost \&\& !first[v] \&\& claims.free(v.plan)/' \
    "${t_shrink_judge[@]}"
control "a released loser claims in place" internal/shrink/shrink.go \
    's/range slices\.Concat\(verdictsFirst\(vs, first, true\), verdictsFirst\(vs, first, false\)\)/range vs/' \
    "${t_shrink_judge[@]}"
control "a withheld fix whose name a fix takes reads as kept" internal/shrink/shrink.go \
    's/\t\t\tif v\.f\.Withheld != "" && !claims\.free\(v\.plan\) \{/\t\t\tif false \&\& v.f.Withheld != "" \&\& !claims.free(v.plan) {/' \
    "${t_shrink_judge[@]}"
# What Main.lean prints of these tables.
control --lean "the Lean table prints the unseen verdict without the container names" proof/Main.lean \
    's/\("unused", toJson \(d\.unused \(UnusedIgnoreUnseen\.config b\)\)\)/("unused", toJson (d.unusedBy { container := false } (UnusedIgnoreUnseen.config b)))/' \
    "${t_ignore_unseen[@]}"
control --lean "the Lean table prints shrink's verdict without constrainedNear" proof/Main.lean \
    's/\("unused", toJson \(d\.unused \(ShrinkIgnore\.config b\)\)\)/("unused", toJson (d.unusedBy { near := false } (ShrinkIgnore.config b)))/' \
    "${t_shrink_ignore[@]}"
control --lean "the Lean table prints shrink's fix without its blockers" proof/Main.lean \
    's/\("fix", toJson i\.fix\)\]/("fix", toJson (i.uses.report == .unused \&\& i.doubt == .none))]/' \
    "${t_shrink[@]}"
control --lean "the Lean table prints the second run as the first" proof/Main.lean \
    's/\("second", Json\.arr \(s₂\.map/("second", Json.arr (s₁.map/' \
    "${t_shrink_judge[@]}"
# The guards, in the Lean port.
control "the Lean port's partial pass offers the deletion" proof/Declscope/Unused.lean \
    's/r\.redundant && p == \.full && /r.redundant \&\& /' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port reports strict under a directive loose reports" proof/Declscope/Surplus.lean \
    's/seesAll && enclosed && !x\.exported && !x\.reached && !looseFires seesAll group/seesAll \&\& enclosed \&\& !x.exported \&\& !x.reached/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port lets a bare ignore answer its sibling" proof/Declscope/UnusedIgnore.lean \
    's/\| \.decl => i\.names == \.unused && a\.siblings\.any/| .decl => i.names.covers \&\& a.siblings.any/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port checks no import of another file" proof/Declscope/RenameGuarded.lean \
    's/    !\(r\.imports \&\& P\.imports\.any \(·\.contains new\)\) \&\&\n//' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port does not check an excluded file's directives" proof/Declscope/RenameReach.lean \
    's/\| \.buildExcluded => !f\.writesOld \&\& !f\.declaresNew \&\& !f\.linksOld/| .buildExcluded => !f.writesOld \&\& !f.declaresNew/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port lets a method take a name an interface asks for" proof/Declscope/RenameSelections.lean \
    's/    \| \.method => !asked\.contains old \&\& !asked\.contains new\n/    | .method => !asked.contains old\n/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port checks no claimed name" proof/Declscope/RenameReserved.lean \
    's/  !orig\.contains n \&\& !\(reserved r\)\.contains n/  !orig.contains n/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port reads no type name of a left-out file" proof/Declscope/UnusedIgnoreUnseen.lean \
    's/    isField \&\& \(g\.typeName \&\& f\.typeName\.writes \|\| g\.container \&\& f\.container\.writes\)/    isField \&\& (g.container \&\& f.container.writes)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port's shrink reads no name in a left-out file" proof/Declscope/ShrinkIgnore.lean \
    's/\(d\.kind == \.other \&\& d\.files\.any \(File\.readLeftOut g\)\)/(false \&\& d.files.any (File.readLeftOut g))/' \
    bash -c 'cd proof && lake build Declscope'

control "the Lean port fixes under a doubt" proof/Declscope/Shrink.lean \
    's/i\.uses\.report == \.unused && i\.doubt == \.none && !i\.blockers\.any/i.uses.report == .unused \&\& !i.blockers.any/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port splits a const set" proof/Declscope/ShrinkSettle.lean \
    's/\(P\.isType s && out s\) \|\|\n        \(List\.range P\.length\)\.any fun e =>\n          e != c && \(P\[e\]\?\.map \(·\.set == some s\)\)\.getD false && !U e/(P.isType s \&\& out s)/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port releases a loser twice" proof/Declscope/ShrinkClaim.lean \
    's/fun i => s\.lost i && !s\.first i && free n name \(getAt FL\) i with/fun i => s.lost i \&\& free n name (getAt FL) i with/' \
    bash -c 'cd proof && lake build Declscope'
control "the Lean port lets a fix keep a claimed name" proof/Declscope/ShrinkClaim.lean \
    's/F i && \(List\.range n\)\.any fun j => F j && before first j i && clash name j i/F i \&\& (List.range n).any fun j => F j \&\& before first j i \&\& clash name j i \&\& first j/' \
    bash -c 'cd proof && lake build Declscope'
# The whole analyzer on generated packages (lean_whole_test.go). The counts
# collect.go hands the naming rule, and Naming.Input.Valid on them; what a
# test file may change (Naming.nonTest_ignores_testFiles, the #443 shape at
# its source); and what report composes, which Scope.members_settle pins.
control "collect counts a test file's namespace without the test files" internal/collect.go \
    's/\t\tif !fi\.isTest\(\) \{\n\t\t\tseen\[/\t\tif true || !fi.isTest() {\n\t\t\tseen[/' \
    "${t_whole_relations[@]}"
control "collect counts a file that declares nothing" internal/collect.go \
    's/\t\tif !fi\.declaresSomething\(\) \{/\t\tif false \&\& !fi.declaresSomething() {/' \
    "${t_whole_agree[@]}"
control "collect counts no test file with the test files" internal/collect.go \
    's/\t\tseenWithTests\[fi\.key\(\)\] = true\n\t\tif !fi\.isTest\(\) \{\n\t\t\tseen\[fi\.key\(\)\] = true\n/\t\tif !fi.isTest() {\n\t\t\tseen[fi.key()] = true\n\t\t\tseenWithTests[fi.key()] = true\n/' \
    "${t_whole_agree[@]}"
control "the report widens a type whose fix is withheld" internal/report.go \
    's/\t\t\tif f\.widens\(t\) \{/\t\t\tif f.rule == rule.Boundary \&\& t.kind == kindType {/' \
    "${t_whole_fix[@]}"
echo
if [ "$ran" -eq 0 ]; then
    echo "no control ran in shard $shard" >&2
    exit 2
fi
if [ "$failed" -ne 0 ]; then
    echo "$ran controls ran, and at least one is not caught"
    exit 1
fi
echo "all $ran controls caught"
