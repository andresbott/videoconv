# videoconv

Web-based video conversion with a UI.

videoconv is becoming a web app for converting video files: you run one binary, open its web UI, and start and
schedule conversion jobs from the browser. This step is the skeleton: the server, its REST API, background jobs with
cron schedules, live progress and logs, and the embedded UI are in place; the conversion job itself comes next. The
home page says "Video conversion coming soon" until then.

The old command-line tool (`videoconv run`, `init`, `probe`) is gone. Its media packages (ffprobe, ffmpeg and the
conversion templates) are kept and will power the conversion job.

## Try it

You need Go 1.26 and Node 22.

```sh
make run-ui
```

This builds the web UI, embeds it, and starts the server on <http://localhost:8081>. There is no login: videoconv is a
single-user app, meant to run behind your own network boundary. Under **Settings → Jobs** you can run the placeholder
job, follow its progress and log, and give it a schedule.

To work on the code, see [DEVELOPMENT.md](DEVELOPMENT.md).

---

Licensed under the [LGPL-3.0](LICENSE).
