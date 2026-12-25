# TrueNAS

`openrsvp/` is the app for the community train of the [TrueNAS catalog](https://github.com/truenas/apps). `questions.yaml` follows the one of their app `actual-budget`, so it is under the LGPL-3.0 like that repository.

1. Open an issue at `truenas/apps` first. They ask for that before a new app.
2. Fork the repository and copy `openrsvp/` to `ix-dev/community/`.
3. Set `lib_version` in `app.yaml` to the newest folder in `library/`, and the port in `questions.yaml` to one that `./.github/scripts/port_validation.py` offers.
4. Run `./.github/scripts/ci.py --app openrsvp --train community --test-file basic-values.yaml` (it needs Docker). Set `version` back to 1.0.0 if it changed.
5. Open a pull request with `deploy/icon.png`, and tick the box about the use of an LLM.

Their robot updates the version from then on.

First sign-in: setup code in the log. Email settings: in the install form.
