#!/usr/bin/env zsh
# Rewrites every reference to a removed or moved ADR to its successor
# (DOC-1): the ADR that took it over, or the explanation page that holds
# its detail. Safe to run again, after merging main too: what it wrote
# is no longer a reference it rewrites.
#
#   dev/adr-references.zsh            rewrite in place
#   dev/adr-references.zsh -n         list the files it would change
#
# It skips migrations (a migration a host ran never changes) and
# generated files (make generate writes them from the
# rewritten sources) and the sidebar, which names the ADR files itself.
set -euo pipefail
cd "${0:A:h}/.."

dry=0
[[ ${1-} == -n ]] && dry=1

# The rewrite. Per file it sees markdown links, ADR file paths and
# "ADR nnnn" texts in one pass, so a link's text is never rewritten
# into a second link.
read -r -d '' rewrite <<'PERL' || true
use strict; use warnings;
our ($file, $indocs, $up, %removed, %always, %sectioned, %renamed, %title);
BEGIN {
  # Removed ADRs: the page that holds their detail.
  %removed = (
    '0005' => 'assistants#who-pays', '0010' => 'agent-tools',
    '0012' => 'notifications',       '0014' => 'user-groups',
    '0015' => 'sign-on',             '0017' => 'shared-channels',
    '0019' => 'guests',              '0020' => 'provisioning',
    '0023' => 'legal-holds',         '0024' => 'system-messages',
    '0029' => 'connectors',          '0030' => 'agent-tools#the-workspace',
    '0031' => 'trust-rules',         '0035' => 'mcp-oauth',
    '0039' => 'templates',
  );
  # ADR 0038 kept only its decision on documents; the polls, the record
  # and the autonomy references mean moved to this page.
  %always = ('0038' => 'documents-and-polls');
  # Kept ADRs whose sections moved: a reference to a section goes to
  # the page, which keeps the section's heading.
  %sectioned = (
    '0006' => 'encryption', '0011' => 'audit-log', '0018' => 'modules',
    '0021' => 'kubernetes', '0032' => 'realtime',
    '0033' => 'api-compatibility', '0034' => 'platform',
    '0037' => 'workflows', '0040' => 'agents',
  );
  %renamed = ('0040-one-participant-model-for-agents' => '0040-agents',
              '0038-channel-document-and-polls' => undef);
  %title = (
    'assistants' => 'How assistants are built', 'agent-tools' => 'Agent tools and sandbox',
    'notifications' => 'Notifications', 'user-groups' => 'User groups',
    'sign-on' => 'Single sign-on', 'shared-channels' => 'Shared channels and link previews',
    'guests' => 'Guests', 'provisioning' => 'Provisioning over SCIM',
    'legal-holds' => 'Legal holds and eDiscovery', 'system-messages' => 'System messages',
    'connectors' => 'Connectors', 'trust-rules' => 'Trust rules',
    'mcp-oauth' => 'OAuth for MCP clients', 'templates' => 'Templates',
    'documents-and-polls' => 'Record, documents and polls', 'encryption' => 'End-to-end encryption',
    'audit-log' => 'Audit log', 'modules' => 'Feature modules', 'kubernetes' => 'Kubernetes',
    'realtime' => 'Realtime and sync', 'api-compatibility' => 'API compatibility and versions',
    'platform' => 'Many instances on one platform', 'workflows' => 'Workflows', 'agents' => 'Agents',
  );
}
$file = $ARGV;
$indocs = $file =~ m{^docs/} ? 1 : 0;
my $depth = () = ($file =~ m{^docs/(.*)/} ? $1 : '') =~ m{[^/]+}g;
$up = '../' x $depth;

sub base { my ($t) = @_; (my $b = $t) =~ s/#.*//; $b }
# A page as the reference's text: a link in the handbook, a path elsewhere.
sub page {
  my ($t) = @_;
  my $b = base($t);
  return 'this page' if $file eq "docs/explanation/$b.md";
  my $a = $t =~ /(#.*)/ ? $1 : '';
  return "[$title{$b}](${up}explanation/$b.md$a)" if $indocs;
  return "docs/explanation/$b.md$a";
}
# The page a number moves to, or undef where the ADR still holds it.
sub target {
  my ($n, $section) = @_;
  return $removed{$n} if exists $removed{$n};
  return $always{$n} if exists $always{$n};
  return $sectioned{$n} if $section && exists $sectioned{$n};
  return undef;
}
# A path to an ADR file, with what stands before "adr/" and the anchor.
sub path {
  my ($pre, $n, $name, $anchor) = @_;
  $anchor //= '';
  my $t = target($n, $anchor ne '');
  if (exists $renamed{"$n-$name"} && defined $renamed{"$n-$name"} && !defined $t) {
    return "${pre}adr/$renamed{\"$n-$name\"}.md$anchor";
  }
  return undef unless defined $t;
  my $page = base($t);
  my $a = $anchor ne '' ? $anchor : ($t =~ /(#.*)/ ? $1 : '');
  return "${pre}explanation/$page.md$a";
}
# "ADR nnnn" or a list "ADR nnnn, mmmm".
sub text {
  my ($all, $nums, $section) = @_;
  my @n = $nums =~ /(\d{4})/g;
  my (@kept, @pages);
  for my $n (@n) {
    my $t = target($n, $section && @n == 1);
    if (defined $t) { my $p = page($t); push @pages, $p unless grep { $_ eq $p } @pages }
    else { push @kept, $n }
  }
  return $all unless @pages;
  my @out;
  push @out, 'ADR ' . join(', ', @kept) if @kept;
  push @out, @pages;
  return join(', ', @out);
}
my $sep = qr{(?:,[ \t]*|[ \t]+and[ \t]+)};
my $cm = qr{(?:\s*(?://|\#|--|\*)?\s*)};
s{
   (?<link>\[(?<ltext>[^\]\n]*)\]\((?<lpre>[^)\s]*?)(?:adr/)?(?<ln>\d{4})-(?<lname>[a-z0-9-]+)\.md(?<lanchor>\#[\w-]+)?\))
 | (?<path>(?<ppre>[\w./-]*?)adr/(?<pn>\d{4})-(?<pname>[a-z0-9-]+-(?:\n[ \t]*(?:--|//|\#|\*)?[ \t]*[a-z0-9-]+)?|[a-z0-9-]+)\.md(?<panchor>\#[\w-]+)?)
 | (?<adr>ADRs?[ \t]*\n?[ \t]*(?:(?://|\#|--|\*)[ \t]*)?(?<nums>\d{4}(?:$sep\d{4})*)(?!\d)(?<sec>(?=,$cm"))?)
}{
  if (defined $+{link}) {
    my ($text, $pre, $n, $name, $anchor, $whole) = ($+{ltext}, $+{lpre}, $+{ln}, $+{lname}, $+{lanchor}, $+{link});
    # A link to a file beside it in docs/adr has no "adr/" in its target.
    my $p = $whole =~ m{\]\([^)]*adr/} ? $pre : ($file =~ m{^docs/adr/} ? '../' : undef);
    my $new = defined $p ? path($p, $n, $name, $anchor) : undef;
    if (defined $new && $file =~ m{^docs/adr/} && $whole !~ m{\]\([^)]*adr/} && $new =~ m{adr/}) {
      $new =~ s{^\.\./adr/}{};
    }
    if (defined $new) {
      my $t = target($n, ($anchor // '') ne '');
      $text =~ s/ADR $n/$title{base($t)}/ if defined $t;
      "[$text]($new)";
    } else { $whole }
  } elsif (defined $+{path}) {
    my ($pre, $n, $name, $anchor, $whole) = ($+{ppre}, $+{pn}, $+{pname}, $+{panchor}, $+{path});
    path($pre, $n, $name, $anchor) // $whole;
  } else {
    text($+{adr}, $+{nums}, defined $+{sec});
  }
}gex;
PERL

files=()
for f in $(git grep -lE 'ADRs?[[:space:]]*[0-9]{4}|ADRs?$|adr/[0-9]{4}-|\]\([0-9]{4}-' -- . \
  ':!dev/adr-references.zsh' ':!docs/.vitepress/nav.ts' ':!tasks/DOC/DOC-1-*' \
  ':!*.gen.go' ':!*.gen.ts' ':!api/openapi.yaml' ':!sqlc.yaml' ':!web/public/llms.txt' \
  ':!**/postgres/gen/**' ':!api/surface/**' ':!**/migrations/**'); do
  files+=$f
done
(( ${#files} )) || exit 0

if (( dry )); then
  for f in $files; do
    perl -0pe "$rewrite" -- $f | cmp -s - $f || print -r -- $f
  done
  exit 0
fi
perl -0pi -e "$rewrite" -- $files
