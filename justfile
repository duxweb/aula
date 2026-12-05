aula_dir := justfile_directory()
preview_root := aula_dir / ".aula" / "admin-preview"

# Start the Go Admin on port 8080 with the local SQLite preview data.
[working-directory("../aula-starter")]
preview:
    @test -s "{{ preview_root }}/storage/aula.sqlite" && test -f "{{ preview_root }}/config/database.toml" && test -f "{{ preview_root }}/storage/install.lock" || { printf '%s\n' 'Missing installed preview data in .aula/admin-preview' >&2; exit 1; }
    env -u AULA_FRONTEND_DIR -u AULA_FRONTEND_URL -u AULA_AI_ENCRYPTION_KEY AULA_ROOT="{{ preview_root }}" AULA_ADDR=127.0.0.1:8080 "{{ aula_dir }}/scripts/dev-go.sh" "{{ aula_dir }}" ../aula-modules ../runa ../dux-orm -- run .
