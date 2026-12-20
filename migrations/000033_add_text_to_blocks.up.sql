-- note: teks polos per block, supaya pencarian menjangkau seluruh isi note, bukan hanya preview
ALTER TABLE blocks ADD COLUMN text text NOT NULL DEFAULT '';

-- note: strict + silent: lax mode menghitung ganda saat `.**` melewati array
UPDATE blocks
SET text = COALESCE((
    SELECT string_agg(v #>> '{}', ' ')
    FROM jsonb_path_query(content, 'strict $.**.text', '{}', true) AS v
    WHERE jsonb_typeof(v) = 'string'
), '');
