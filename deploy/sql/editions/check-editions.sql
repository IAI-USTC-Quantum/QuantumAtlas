-- Disposable database only. Tests use a synthetic work; no changes survive.
BEGIN;
DO $test$
DECLARE
    pid text := 'qa_fixture_editions';
    arx text := '9912.00000';
    pub text := '10.0000/fixture/doc';
    pref record;
    asset bigint;
    key text;
BEGIN
    INSERT INTO public.papers(paper_id,arxiv_id) VALUES (pid,arx);
    INSERT INTO public.paper_identities(identity_key,paper_id,kind)
        VALUES ('doi:'||pub,pid,'doi'), ('doi:10.48550/arxiv.'||arx,pid,'doi'),
               ('arxiv_version:'||arx||'v4',pid,'arxiv_version');
    INSERT INTO public.paper_assets(paper_id,source,arxiv_version,pdf_path,mineru_md_path,mineru_json_path)
        VALUES(pid,'arxiv',2,'fixture2.pdf','fixture2.md','fixture2.json'),
              (pid,'arxiv',1,'fixture1.pdf',NULL,NULL);
    IF EXISTS (SELECT 1 FROM qatlas_editions.paper_editions
               WHERE paper_id=pid AND (kind='published' OR doi LIKE '10.48550/%')) THEN
        RAISE EXCEPTION 'unproven publisher identity';
    END IF;
    SELECT * INTO STRICT pref FROM qatlas_editions.paper_version_choices WHERE paper_id=pid;
    IF pref.latest_preprint IS DISTINCT FROM 'arxiv:'||arx||'v4'
       OR pref.reading_edition IS NOT NULL
       OR pref.legacy_md_candidate IS DISTINCT FROM 'arxiv:'||arx||'v2'
    THEN RAISE EXCEPTION 'legacy or identity-only selection failed'; END IF;
    IF (SELECT previous_known_edition FROM qatlas_editions.preprint_history
        WHERE paper_id=pid AND version_no=4) IS DISTINCT FROM 'arxiv:'||arx||'v2'
    THEN RAISE EXCEPTION 'version history gap not preserved'; END IF;

    INSERT INTO public.paper_assets(paper_id,source,pdf_path)
        VALUES(pid,'published','doi/10.0000/fixture__doc.pdf') RETURNING asset_id INTO asset;
    INSERT INTO qatlas_editions.review(paper_id,edition_key,decision,evidence)
        VALUES(pid,'arxiv:'||arx||'v4','withdrawn','{"basis":"fixture"}');
    INSERT INTO public.paper_sources(source_id,paper_id,origin,sha256,objstore_key,size_bytes)
        VALUES('src_editions_fixture',pid,'arxiv:v1',repeat('0',64),'content/fixture/source.pdf',10);
    INSERT INTO public.paper_source_imports(paper_id,legacy_key,source_id)
        VALUES(pid,'pdf/fixture1.pdf','src_editions_fixture');
    INSERT INTO public.parse_revisions(revision_id,paper_id,source_id,schema,schema_version,artifact_sha256,objstore_key)
        VALUES('pr_editions_fixture',pid,'src_editions_fixture','mineru.native.middle','pdf_info-v1',repeat('1',64),'fixture/layout.json');
    IF EXISTS (SELECT 1 FROM qatlas_editions.reading_sources WHERE paper_id=pid)
    THEN RAISE EXCEPTION 'unpublished parse became a reading target'; END IF;
    INSERT INTO public.parse_bundles(revision_id,paper_id,source_id,source_pdf_sha256,manifest_key,
                                      manifest_sha256,middle_path,markdown_path)
        VALUES('pr_editions_fixture',pid,'src_editions_fixture',repeat('0',64),'fixture/manifest.json',
               repeat('2',64),'layout.json','full.md');
    SELECT * INTO STRICT pref FROM qatlas_editions.paper_version_choices WHERE paper_id=pid;
    IF pref.citation_edition IS DISTINCT FROM 'doi:'||pub
       OR pref.latest_preprint IS DISTINCT FROM 'arxiv:'||arx||'v2'
       OR pref.reading_edition IS DISTINCT FROM 'arxiv:'||arx||'v1'
       OR pref.reading_source_id IS DISTINCT FROM 'src_editions_fixture'
       OR pref.reading_revision_id IS DISTINCT FROM 'pr_editions_fixture'
    THEN RAISE EXCEPTION 'citation, preprint and reading must be independent'; END IF;
    IF NOT EXISTS (
        SELECT 1 FROM qatlas_editions.edition_links WHERE paper_id=pid
         AND from_edition='arxiv:'||arx||'v2' AND to_edition='doi:'||pub
         AND relation='publication_for_work'
    ) THEN RAISE EXCEPTION 'publication edge missing'; END IF;
    UPDATE public.paper_assets SET pdf_sha256=repeat('0',64)
        WHERE paper_id=pid AND (asset_id=asset OR arxiv_version=1);
    IF NOT EXISTS (SELECT 1 FROM qatlas_editions.shared_pdf WHERE paper_id=pid
                   AND publication='doi:'||pub AND preprint='arxiv:'||arx||'v1')
    THEN RAISE EXCEPTION 'shared file went undetected'; END IF;
    INSERT INTO qatlas_editions.curated(paper_id,edition_key,kind,evidence)
        VALUES(pid,'curated:erratum','corrected','{"basis":"fixture"}');
    SELECT citation_edition INTO STRICT key FROM qatlas_editions.paper_version_choices WHERE paper_id=pid;
    IF key IS DISTINCT FROM 'curated:erratum' THEN RAISE EXCEPTION 'correction missing'; END IF;
    INSERT INTO qatlas_editions.review(paper_id,edition_key,decision,evidence)
        VALUES(pid,'curated:erratum','retracted','{"basis":"fixture"}');
    SELECT citation_edition INTO STRICT key FROM qatlas_editions.paper_version_choices WHERE paper_id=pid;
    IF key IS DISTINCT FROM 'doi:'||pub THEN RAISE EXCEPTION 'retraction ignored'; END IF;
END;
$test$;
ROLLBACK;
