# Examples

## Compress a folder

```bash
compretz -s ./photos -t png,jpg,jpeg,webp -limit 20 -o ./optimized
```

## Replace the source images

```bash
compretz -s ./photos -replace -t png,jpg,jpeg,webp
```

## Start the local web app

```bash
go run ./cmd/compretz serve -a 127.0.0.1:8080
```

## Keep or clean up codecs

```bash
compretz -s ./photos -p keep
compretz -s ./photos -p cleanup
```
