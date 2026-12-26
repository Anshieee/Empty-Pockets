# Benchmarks

Measured on 26 December 2026 with Go 1.27.4 on Windows 11.

Laptop: HP OMEN 16-xd0xxx, AMD Ryzen 7 7840HS (8 cores, 16 threads), Samsung MZVL81T0 1 TB SSD.

| Test | Target | Result |
| --- | --- | --- |
| Memory that Go takes for one JPEG of 4 GB | Under 64 MB | 16 MB |
| Peak memory of the program, folder with 1,000 photos | Under 64 MB | 29 MB |
| Peak memory of the program, DOCX with one image of 30 MB | Under 64 MB | **73 MB, over the target** |
| Clean 1,000 JPEG files of 5 MB each | Under 20 seconds | 12.8 seconds |
| Inspect a 5 MB JPEG | Under 5 ms | 1.2 ms |
| Start the program and print the version | Under 50 ms | 7 to 8 ms, and 30 ms the first time |
| Size of the Windows program | Under 15 MB | 8.1 MB |

The folder test used new files, so a part of the data was still in the file cache of Windows. A test with an empty cache can be slower.

A document needs more memory than a photo, because the tool holds one image of the document in memory. The largest allowed image has 32 MB. In a folder, each worker can hold one image. Eight documents with an image of 30 MB each took 267 MB at the peak.

## Measure it yourself

The speed of one photo and of a small folder:

```sh
go test -run "^$" -bench . -benchmem -count 10 ./internal/engine
```

The memory for a 4 GB photo. This test makes the photo while it reads, so it needs no disk space. CI runs it on each pull request.

```sh
go test -run 4GB -v ./internal/engine
```

A large folder. This needs 10 GB of free disk space.

```sh
go run ./testdata/gen/write -album 1000 samples/album
go build -o pockets ./cmd/pockets
time ./pockets empty samples/album
```

In PowerShell, use `Measure-Command { .\pockets.exe empty samples\album }` for the last line. Delete `samples/album` when you are done.

## Compare two versions

Save the output of the first command before and after your change, then compare:

```sh
go run golang.org/x/perf/cmd/benchstat@latest before.txt after.txt
```

CI does this for each pull request. The numbers are in the summary of the `benchmark` job.
