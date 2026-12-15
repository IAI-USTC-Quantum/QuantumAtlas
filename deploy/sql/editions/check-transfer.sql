-- Only for disposable test databases. This transaction never commits.
BEGIN;
DO $test$
DECLARE
    lhs text := 'qa_test_editions_left';
    rhs text := 'qa_test_editions_right';
    old_id bigint;
    new_id bigint;
    published_id bigint;
BEGIN
    INSERT INTO public.papers(paper_id,arxiv_id) VALUES
        (lhs, 'test-editions-left'), (rhs, 'test-editions-right');
    INSERT INTO public.paper_assets(paper_id, source, arxiv_version, pdf_path)
        VALUES(lhs,'arxiv',1,'fixture/v1.pdf') RETURNING asset_id INTO old_id;
    INSERT INTO public.paper_assets(paper_id, source, arxiv_version, pdf_path)
        VALUES(lhs,'arxiv',2,'fixture/v2.pdf') RETURNING asset_id INTO new_id;
    INSERT INTO public.paper_assets(paper_id, source, pdf_path)
        VALUES(rhs,'published','fixture/pub.pdf') RETURNING asset_id INTO published_id;

    UPDATE public.paper_assets SET paper_id=lhs WHERE paper_id=rhs;
    IF (SELECT default_asset_id FROM public.papers WHERE paper_id=rhs) IS NOT NULL
       OR (SELECT default_asset_id FROM public.papers WHERE paper_id=lhs) IS DISTINCT FROM published_id
    THEN RAISE EXCEPTION 'transfer to existing work failed'; END IF;

    UPDATE public.paper_assets SET paper_id=rhs WHERE asset_id=published_id;
    IF (SELECT default_asset_id FROM public.papers WHERE paper_id=lhs) IS DISTINCT FROM new_id
    THEN RAISE EXCEPTION 'fallback to latest arXiv version failed'; END IF;
    UPDATE public.paper_assets SET paper_id=rhs WHERE asset_id=new_id;
    IF (SELECT default_asset_id FROM public.papers WHERE paper_id=lhs) IS DISTINCT FROM old_id
       OR (SELECT default_asset_id FROM public.papers WHERE paper_id=rhs) IS DISTINCT FROM published_id
    THEN RAISE EXCEPTION 'transfer changed publication priority'; END IF;
END;
$test$;
ROLLBACK;
