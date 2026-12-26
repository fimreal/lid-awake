package cli

import (
	"fmt"
	"io"
	"strings"
)

// CompletionScript returns the deterministic, locale-independent static shell
// completion script for the requested shell ("bash", "zsh", or "fish").
func CompletionScript(shell string) (string, bool) {
	switch shell {
	case "bash":
		return bashCompletionScript, true
	case "zsh":
		return zshCompletionScript, true
	case "fish":
		return fishCompletionScript, true
	default:
		return "", false
	}
}

func (a *App) cmdCompletion(args []string) int {
	lang := CurrentLanguage()
	m := catalogFor(lang)
	if len(args) == 0 {
		txt, _ := CommandHelpFor(lang, "completion")
		if _, err := io.WriteString(a.Stdout, txt); err != nil {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrCompletionWriteFailedFmt, err)
			return ExitRuntime
		}
		return ExitOK
	}

	var shell string
	hasShell := false
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			txt, _ := CommandHelpFor(lang, "completion")
			if _, err := io.WriteString(a.Stdout, txt); err != nil {
				_, _ = fmt.Fprintf(a.Stderr, m.ErrCompletionWriteFailedFmt, err)
				return ExitRuntime
			}
			return ExitOK
		}
		if strings.HasPrefix(arg, "-") {
			_, _ = fmt.Fprintf(a.Stderr, m.ErrCompletionUnsupportedArgFmt, arg)
			return ExitInvalidArg
		}
		if hasShell {
			_, _ = fmt.Fprintln(a.Stderr, m.ErrCompletionTooManyArgs)
			return ExitInvalidArg
		}
		shell = arg
		hasShell = true
	}

	script, ok := CompletionScript(shell)
	if !ok {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrCompletionUnknownShellFmt, shell)
		return ExitInvalidArg
	}

	if _, err := io.WriteString(a.Stdout, script); err != nil {
		_, _ = fmt.Fprintf(a.Stderr, m.ErrCompletionWriteFailedFmt, err)
		return ExitRuntime
	}
	return ExitOK
}

const bashCompletionScript = `# bash completion for lid-awake (static, no runtime probes)

_lid_awake_complete_flag_eq() {
  local flag="$1"
  local values="$2"
  local cur="$3"
  local val="${cur#"${flag}="}"
  if [[ "$COMP_WORDBREAKS" == *=* ]]; then
    COMPREPLY=( $(compgen -W "$values" -- "$val") )
  else
    COMPREPLY=( $(compgen -P "${flag}=" -W "$values" -- "$val") )
  fi
}

_lid_awake_complete_files() {
  local cur="$1"
  if compopt -o default 2>/dev/null; then
    COMPREPLY=()
    return 0
  fi
  local item escaped
  while IFS= read -r item; do
    [[ -n "$item" ]] || continue
    if [[ -d "$item" ]]; then
      printf -v escaped '%q/' "$item"
    else
      printf -v escaped '%q' "$item"
    fi
    COMPREPLY+=("$escaped")
  done <<EOF
$(compgen -f -- "$cur")
EOF
}

_lid_awake() {
  local cur prev cmd subcmd i dd_idx
  local commands="enable disable run lease status config install uninstall completion version upgrade help"

  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev=""
  if (( COMP_CWORD > 0 )); then
    prev="${COMP_WORDS[COMP_CWORD-1]}"
  fi

  if (( COMP_CWORD == 1 )); then
    if [[ "$cur" == -* ]]; then
      COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
    else
      COMPREPLY=( $(compgen -W "$commands" -- "$cur") )
    fi
    return 0
  fi

  cmd="${COMP_WORDS[1]}"

  case "$cmd" in
    enable)
      case "$cur" in
        --on=*)
          _lid_awake_complete_flag_eq "--on" "ac battery" "$cur"
          return 0
          ;;
        --for=*)
          _lid_awake_complete_flag_eq "--for" "30m 1h 2h 4h" "$cur"
          return 0
          ;;
      esac
      if [[ "$cur" == "=" ]]; then
        case "$prev" in
          --on)
            COMPREPLY=( $(compgen -W "ac battery" -- "") )
            return 0
            ;;
          --for)
            COMPREPLY=( $(compgen -W "30m 1h 2h 4h" -- "") )
            return 0
            ;;
        esac
      fi
      if [[ "$prev" == "=" && $COMP_CWORD -ge 3 ]]; then
        prev="${COMP_WORDS[COMP_CWORD-2]}"
      fi
      case "$prev" in
        --on)
          COMPREPLY=( $(compgen -W "ac battery" -- "$cur") )
          return 0
          ;;
        --for)
          COMPREPLY=( $(compgen -W "30m 1h 2h 4h" -- "$cur") )
          return 0
          ;;
      esac
      COMPREPLY=( $(compgen -W "--on --for -h --help" -- "$cur") )
      return 0
      ;;

    disable)
      COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
      return 0
      ;;

    run)
      dd_idx=-1
      for (( i = 2; i < COMP_CWORD; i++ )); do
        if [[ "${COMP_WORDS[i]}" == "--" ]]; then
          dd_idx=$i
          break
        fi
      done
      if (( dd_idx >= 0 )); then
        if (( COMP_CWORD == dd_idx + 1 )); then
          if [[ "$cur" == */* ]]; then
            _lid_awake_complete_files "$cur"
          else
            local IFS=$'\n'
            COMPREPLY=( $(compgen -c -- "$cur") )
          fi
        else
          _lid_awake_complete_files "$cur"
        fi
        return 0
      fi
      case "$cur" in
        --on=*)
          _lid_awake_complete_flag_eq "--on" "ac battery" "$cur"
          return 0
          ;;
        --display-sleep=*)
          _lid_awake_complete_flag_eq "--display-sleep" "0 1 2 5 10" "$cur"
          return 0
          ;;
        --lock-on-lid-close=*)
          _lid_awake_complete_flag_eq "--lock-on-lid-close" "on off" "$cur"
          return 0
          ;;
      esac
      if [[ "$cur" == "=" ]]; then
        case "$prev" in
          --on)
            COMPREPLY=( $(compgen -W "ac battery" -- "") )
            return 0
            ;;
          --display-sleep)
            COMPREPLY=( $(compgen -W "0 1 2 5 10" -- "") )
            return 0
            ;;
          --lock-on-lid-close)
            COMPREPLY=( $(compgen -W "on off" -- "") )
            return 0
            ;;
        esac
      fi
      if [[ "$prev" == "=" && $COMP_CWORD -ge 3 ]]; then
        prev="${COMP_WORDS[COMP_CWORD-2]}"
      fi
      case "$prev" in
        --on)
          COMPREPLY=( $(compgen -W "ac battery" -- "$cur") )
          return 0
          ;;
        --display-sleep)
          COMPREPLY=( $(compgen -W "0 1 2 5 10" -- "$cur") )
          return 0
          ;;
        --lock-on-lid-close)
          COMPREPLY=( $(compgen -W "on off" -- "$cur") )
          return 0
          ;;
      esac
      COMPREPLY=( $(compgen -W "--detach --on --display-sleep --lock-on-lid-close -h --help" -- "$cur") )
      return 0
      ;;

    lease)
      if (( COMP_CWORD == 2 )); then
        if [[ "$cur" == -* ]]; then
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
        else
          COMPREPLY=( $(compgen -W "list stop" -- "$cur") )
        fi
        return 0
      fi
      subcmd="${COMP_WORDS[2]}"
      case "$subcmd" in
        list)
          COMPREPLY=( $(compgen -W "--json -h --help" -- "$cur") )
          return 0
          ;;
        stop)
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
          return 0
          ;;
      esac
      return 0
      ;;

    status)
      COMPREPLY=( $(compgen -W "--verbose --json -h --help" -- "$cur") )
      return 0
      ;;

    config)
      if (( COMP_CWORD == 2 )); then
        if [[ "$cur" == -* ]]; then
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
        else
          COMPREPLY=( $(compgen -W "get set" -- "$cur") )
        fi
        return 0
      fi
      subcmd="${COMP_WORDS[2]}"
      case "$subcmd" in
        get)
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
          return 0
          ;;
        set)
          if (( COMP_CWORD == 3 )); then
            if [[ "$cur" == -* ]]; then
              COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
            else
              COMPREPLY=( $(compgen -W "min-battery display-sleep lock-on-lid-close thermal-guardrail" -- "$cur") )
            fi
            return 0
          fi
          if (( COMP_CWORD == 4 )); then
            if [[ "$cur" == -* ]]; then
              COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
              return 0
            fi
            case "${COMP_WORDS[3]}" in
              lock-on-lid-close|thermal-guardrail)
                COMPREPLY=( $(compgen -W "on off" -- "$cur") )
                ;;
              min-battery)
                COMPREPLY=( $(compgen -W "10 15 20 25 30" -- "$cur") )
                ;;
              display-sleep)
                COMPREPLY=( $(compgen -W "0 1 2 5 10" -- "$cur") )
                ;;
            esac
            return 0
          fi
          return 0
          ;;
      esac
      return 0
      ;;

    install)
      COMPREPLY=( $(compgen -W "--idempotent -h --help" -- "$cur") )
      return 0
      ;;

    uninstall|version|upgrade|update)
      COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
      return 0
      ;;

    completion)
      if (( COMP_CWORD == 2 )); then
        if [[ "$cur" == -* ]]; then
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
        else
          COMPREPLY=( $(compgen -W "bash zsh fish" -- "$cur") )
        fi
      fi
      return 0
      ;;

    help)
      if (( COMP_CWORD == 2 )); then
        if [[ "$cur" == -* ]]; then
          COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
        else
          COMPREPLY=( $(compgen -W "$commands" -- "$cur") )
        fi
      fi
      return 0
      ;;
  esac

  return 0
}

complete -F _lid_awake lid-awake
`

const zshCompletionScript = `#compdef lid-awake
# zsh completion for lid-awake (static, no runtime probes)

_lid-awake_enable() {
  _arguments -S \
    '--on=[Power source condition]:policy:(ac battery)' \
    '--for=[Auto-expire after duration]:duration:(30m 1h 2h 4h)' \
    '(-h --help)'{-h,--help}'[Show help information]'
}

_lid-awake_run() {
  local i
  for (( i = 2; i < CURRENT; i++ )); do
    if [[ "${words[i]}" == "--" ]]; then
      shift i words
      (( CURRENT -= i ))
      _normal
      return
    fi
  done

  _arguments -S \
    '--detach[Run in background detached from terminal]' \
    '--on=[Power source condition for this lease]:policy:(ac battery)' \
    '--display-sleep=[Lid-closed display sleep timeout in minutes]:minutes:(0 1 2 5 10)' \
    '--lock-on-lid-close=[Automatically lock screen on lid close for this lease]:toggle:(on off)' \
    '(-h --help)'{-h,--help}'[Show help information]'
}

_lid-awake_lease() {
  local context state state_descr line
  typeset -A opt_args

  _arguments -C \
    '(-h --help)'{-h,--help}'[Show help information]' \
    '1:subcommand:->subcommand' \
    '*::arg:->args'

  case "$state" in
    subcommand)
      local -a subcommands=(
        'list:List active run keep-awake leases'
        'stop:Release a lease and stop its process'
      )
      _describe -t subcommands 'lease subcommand' subcommands
      ;;
    args)
      case "${words[1]}" in
        list)
          _arguments \
            '--json[Output active leases in JSON format]' \
            '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        stop)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
      esac
      ;;
  esac
}

_lid-awake_config_set() {
  local context state state_descr line
  typeset -A opt_args

  _arguments -C \
    '(-h --help)'{-h,--help}'[Show help information]' \
    '1:key:->key' \
    '2:value:->value'

  case "$state" in
    key)
      local -a keys=(
        'min-battery:Low-battery pause threshold (5..95)'
        'display-sleep:Display sleep timeout on lid close in minutes (0..180)'
        'lock-on-lid-close:Automatically lock screen on lid close (on|off)'
        'thermal-guardrail:Thermal guardrail mode (on|off)'
      )
      _describe -t config-keys 'config key' keys
      ;;
    value)
      case "${line[1]}" in
        lock-on-lid-close|thermal-guardrail)
          _values 'toggle' 'on' 'off'
          ;;
        min-battery)
          _values 'percent' '10' '15' '20' '25' '30'
          ;;
        display-sleep)
          _values 'minutes' '0' '1' '2' '5' '10'
          ;;
      esac
      ;;
  esac
}

_lid-awake_config() {
  local context state state_descr line
  typeset -A opt_args

  _arguments -C \
    '(-h --help)'{-h,--help}'[Show help information]' \
    '1:subcommand:->subcommand' \
    '*::arg:->args'

  case "$state" in
    subcommand)
      local -a subcommands=(
        'get:Show current persistent policy and settings'
        'set:Update a persistent setting'
      )
      _describe -t subcommands 'config subcommand' subcommands
      ;;
    args)
      case "${words[1]}" in
        get)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        set)
          _lid-awake_config_set
          ;;
      esac
      ;;
  esac
}

_lid-awake() {
  local context state state_descr line
  typeset -A opt_args

  _arguments -C \
    '(-h --help)'{-h,--help}'[Show help information]' \
    '1:command:->command' \
    '*::arg:->args'

  case "$state" in
    command)
      local -a commands=(
        'enable:Enable persistent lid-closed keep-awake policy'
        'disable:Disable persistent keep-awake policy'
        'run:Keep awake temporarily while a command runs'
        'lease:List or stop active run keep-awake leases'
        'status:Show lid-close sleep status, power, and active leases'
        'config:View or update persistent settings'
        'install:Install and start the background service'
        'uninstall:Restore defaults and uninstall the background service'
        'completion:Generate static shell completion script'
        'version:Show version and build information'
        'upgrade:Self-update or roll back to a GitHub Release version'
        'help:Show command help'
      )
      _describe -t commands 'lid-awake command' commands
      ;;
    args)
      case "${words[1]}" in
        enable)
          _lid-awake_enable
          ;;
        disable)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        run)
          _lid-awake_run
          ;;
        lease)
          _lid-awake_lease
          ;;
        status)
          _arguments \
            '--verbose[Show full status details]' \
            '--json[Output status in stable JSON format]' \
            '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        config)
          _lid-awake_config
          ;;
        install)
          _arguments \
            '--idempotent[Skip reload if the background service is already running]' \
            '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        uninstall)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        completion)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help information]' \
            '1:shell:(bash zsh fish)'
          ;;
        version)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        upgrade|update)
          _arguments '(-h --help)'{-h,--help}'[Show help information]'
          ;;
        help)
          _arguments \
            '(-h --help)'{-h,--help}'[Show help information]' \
            '1:command:(enable disable run lease status config install uninstall completion version upgrade help)'
          ;;
      esac
      ;;
  esac
}

if [[ "${funcstack[1]:-}" == "_lid-awake" ]]; then
  _lid-awake "$@"
elif (( $+functions[compdef] )); then
  compdef _lid-awake lid-awake
fi
`

const fishCompletionScript = `# fish completion for lid-awake (static, no runtime probes)

function __lid_awake_tokens
  commandline -opc
end

function __lid_awake_needs_command
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -eq 1
end

function __lid_awake_using_subcommand
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -ge 2; and test "$tokens[2]" = "$argv[1]"
end

function __lid_awake_using_subcommand_exact
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -eq 2; and test "$tokens[2]" = "$argv[1]"
end

function __lid_awake_using_subcommand2
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -ge 3; and test "$tokens[2]" = "$argv[1]"; and test "$tokens[3]" = "$argv[2]"
end

function __lid_awake_using_subcommand2_exact
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -eq 3; and test "$tokens[2]" = "$argv[1]"; and test "$tokens[3]" = "$argv[2]"
end

function __lid_awake_config_set_value
  set -l tokens (__lid_awake_tokens)
  test (count $tokens) -eq 4; and test "$tokens[2]" = "config"; and test "$tokens[3]" = "set"; and test "$tokens[4]" = "$argv[1]"
end

function __lid_awake_run_before_dd
  set -l tokens (__lid_awake_tokens)
  if test (count $tokens) -lt 2; or test "$tokens[2]" != "run"
    return 1
  end
  not contains -- -- $tokens[3..-1]
end

function __lid_awake_run_after_dd
  set -l tokens (__lid_awake_tokens)
  if test (count $tokens) -lt 3; or test "$tokens[2]" != "run"
    return 1
  end
  contains -- -- $tokens[3..-1]
end

function __lid_awake_run_cmd_pos
  set -l tokens (__lid_awake_tokens)
  if test (count $tokens) -lt 3; or test "$tokens[2]" != "run"
    return 1
  end
  set -l dd_idx (contains -i -- -- $tokens[3..-1])
  test -n "$dd_idx"; and test (math "$dd_idx + 2") -eq (count $tokens)
end

function __lid_awake_complete_run_command
  set -l cur (commandline -ct)
  if string match -q '*/*' -- "$cur"; or string match -q -- '-*' "$cur"
    return
  end
  for dir in $PATH
    if test -d "$dir"
      for f in "$dir"/*
        if test -f "$f"; and test -x "$f"
          string replace -r '.*/' '' -- "$f"
        end
      end
    end
  end
  builtin -n
  functions -n | string match -v '__lid_awake_*'
end

# Disable file completion everywhere except after lid-awake run --
complete -c lid-awake -n 'not __lid_awake_run_after_dd' -f

# Top-level commands and help flags
complete -c lid-awake -n '__lid_awake_needs_command' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_needs_command' -a enable -d 'Enable persistent lid-closed keep-awake policy'
complete -c lid-awake -n '__lid_awake_needs_command' -a disable -d 'Disable persistent keep-awake policy'
complete -c lid-awake -n '__lid_awake_needs_command' -a run -d 'Keep awake temporarily while a command runs'
complete -c lid-awake -n '__lid_awake_needs_command' -a lease -d 'List or stop active run keep-awake leases'
complete -c lid-awake -n '__lid_awake_needs_command' -a status -d 'Show lid-close sleep status, power, and active leases'
complete -c lid-awake -n '__lid_awake_needs_command' -a config -d 'View or update persistent settings'
complete -c lid-awake -n '__lid_awake_needs_command' -a install -d 'Install and start the background service'
complete -c lid-awake -n '__lid_awake_needs_command' -a uninstall -d 'Restore defaults and uninstall the background service'
complete -c lid-awake -n '__lid_awake_needs_command' -a completion -d 'Generate static shell completion script'
complete -c lid-awake -n '__lid_awake_needs_command' -a version -d 'Show version and build information'
complete -c lid-awake -n '__lid_awake_needs_command' -a upgrade -d 'Self-update or roll back to a GitHub Release version'
complete -c lid-awake -n '__lid_awake_needs_command' -a help -d 'Show command help'

# enable
complete -c lid-awake -n '__lid_awake_using_subcommand enable' -l on -x -a 'ac battery' -d 'Power source condition'
complete -c lid-awake -n '__lid_awake_using_subcommand enable' -l for -x -a '30m 1h 2h 4h' -d 'Auto-expire after duration'
complete -c lid-awake -n '__lid_awake_using_subcommand enable' -s h -l help -d 'Show help information'

# disable
complete -c lid-awake -n '__lid_awake_using_subcommand disable' -s h -l help -d 'Show help information'

# run (only before --; after -- complete command names at first word and keep file completion)
complete -c lid-awake -n '__lid_awake_run_before_dd' -l detach -d 'Run in background detached from terminal'
complete -c lid-awake -n '__lid_awake_run_before_dd' -l on -x -a 'ac battery' -d 'Power source condition for this lease'
complete -c lid-awake -n '__lid_awake_run_before_dd' -l display-sleep -x -a '0 1 2 5 10' -d 'Lid-closed display sleep timeout in minutes'
complete -c lid-awake -n '__lid_awake_run_before_dd' -l lock-on-lid-close -x -a 'on off' -d 'Automatically lock screen on lid close for this lease'
complete -c lid-awake -n '__lid_awake_run_before_dd' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_run_cmd_pos' -a '(__lid_awake_complete_run_command)'

# lease
complete -c lid-awake -n '__lid_awake_using_subcommand_exact lease' -a list -d 'List active run keep-awake leases'
complete -c lid-awake -n '__lid_awake_using_subcommand_exact lease' -a stop -d 'Release a lease and stop its process'
complete -c lid-awake -n '__lid_awake_using_subcommand_exact lease' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand2 lease list' -l json -d 'Output active leases in JSON format'
complete -c lid-awake -n '__lid_awake_using_subcommand2 lease list' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand2 lease stop' -s h -l help -d 'Show help information'

# status
complete -c lid-awake -n '__lid_awake_using_subcommand status' -l verbose -d 'Show full status details'
complete -c lid-awake -n '__lid_awake_using_subcommand status' -l json -d 'Output status in stable JSON format'
complete -c lid-awake -n '__lid_awake_using_subcommand status' -s h -l help -d 'Show help information'

# config
complete -c lid-awake -n '__lid_awake_using_subcommand_exact config' -a get -d 'Show current persistent policy and settings'
complete -c lid-awake -n '__lid_awake_using_subcommand_exact config' -a set -d 'Update a persistent setting'
complete -c lid-awake -n '__lid_awake_using_subcommand_exact config' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand2 config get' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand2_exact config set' -a min-battery -d 'Low-battery pause threshold (5..95)'
complete -c lid-awake -n '__lid_awake_using_subcommand2_exact config set' -a display-sleep -d 'Display sleep timeout on lid close in minutes (0..180)'
complete -c lid-awake -n '__lid_awake_using_subcommand2_exact config set' -a lock-on-lid-close -d 'Automatically lock screen on lid close (on|off)'
complete -c lid-awake -n '__lid_awake_using_subcommand2_exact config set' -a thermal-guardrail -d 'Thermal guardrail mode (on|off)'
complete -c lid-awake -n '__lid_awake_using_subcommand2 config set' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_config_set_value lock-on-lid-close' -a 'on off'
complete -c lid-awake -n '__lid_awake_config_set_value thermal-guardrail' -a 'on off'
complete -c lid-awake -n '__lid_awake_config_set_value min-battery' -a '10 15 20 25 30'
complete -c lid-awake -n '__lid_awake_config_set_value display-sleep' -a '0 1 2 5 10'

# install / uninstall / version / upgrade / update
complete -c lid-awake -n '__lid_awake_using_subcommand install' -l idempotent -d 'Skip reload if the background service is already running'
complete -c lid-awake -n '__lid_awake_using_subcommand install' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand uninstall' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand version' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand upgrade' -s h -l help -d 'Show help information'
complete -c lid-awake -n '__lid_awake_using_subcommand update' -s h -l help -d 'Show help information'

# completion
complete -c lid-awake -n '__lid_awake_using_subcommand_exact completion' -a 'bash zsh fish' -d 'Target shell'
complete -c lid-awake -n '__lid_awake_using_subcommand completion' -s h -l help -d 'Show help information'

# help
complete -c lid-awake -n '__lid_awake_using_subcommand_exact help' -a 'enable disable run lease status config install uninstall completion version upgrade help'
complete -c lid-awake -n '__lid_awake_using_subcommand help' -s h -l help -d 'Show help information'
`
