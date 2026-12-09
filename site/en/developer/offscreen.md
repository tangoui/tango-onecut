# Offscreen verification

The offscreen workflow uses real Tango views and `ui.Driver`, with test doubles for file selection and the audio clock. Tests can exercise the draft-to-export workflow and write screenshots, rendered samples, and measurements to a report directory.

## Draft workflow test {#draft-workflow}

Run from the repository root. Set `phase0` to the existing phase 0 media and report directory and `phase1` to the location for this run's reports.

```sh
phase0=/absolute/path/to/reports/phase0
phase1=/absolute/path/to/reports/phase1
sh scripts/phase1-fixtures.sh "$phase0" "$phase1"
YIJIAN_PHASE1_REPORT="$phase1" CGO_ENABLED=1 \
  go test -count=1 -v ./internal/ui/editor -run '^TestNativeDraftWorkflow$'
```

The `evidence:` line in the test log points to the generated `workflow-*` directory.

## Additional checks {#additional-checks}

See the [repository's offscreen verification notes](https://github.com/tangoui/tango-onecut/blob/main/docs/dev/offscreen-verification.md) for timeline, compositing, Metal, and local AI test commands. Offscreen runs substitute native device interaction. Check window presentation and microphones on target hardware.
