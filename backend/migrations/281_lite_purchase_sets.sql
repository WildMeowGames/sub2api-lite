-- A purchase set is only a relationship between local orders. Neither
-- payment nor inventory propagates from one member to another.
CREATE TABLE lite_purchase_sets (
 order_id bigint PRIMARY KEY REFERENCES lite_orders,
 first_order bigint NOT NULL REFERENCES lite_orders,
 linked_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX lite_purchase_set_members ON lite_purchase_sets(first_order,order_id);

ALTER FUNCTION lite_buy(text,jsonb) RENAME TO lite_buy_single;
CREATE FUNCTION lite_buy(action text,p jsonb) RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE
 anchor bigint:=(p->>'with_order')::bigint;
 link_to lite_orders;
 oid bigint;
 group_id bigint;
 n integer;
BEGIN
 IF action<>'order' OR anchor IS NULL THEN RETURN lite_buy_single(action,p); END IF;
 SELECT * INTO link_to FROM lite_orders WHERE id=anchor FOR UPDATE;
 IF NOT FOUND OR link_to.cancelled_at IS NOT NULL OR link_to.product='fee' OR p->>'product' NOT IN ('account','phone') THEN
   RAISE EXCEPTION '关联的采购单不存在、已取消或属于共用费用';
 END IF;
 SELECT first_order INTO group_id FROM lite_purchase_sets WHERE order_id=anchor;
 group_id:=coalesce(group_id,anchor);
 PERFORM id FROM lite_orders WHERE id=group_id FOR UPDATE;
 SELECT count(*) INTO n FROM lite_purchase_sets WHERE first_order=group_id;
 IF greatest(n,1) IS DISTINCT FROM (p->>'expected_members')::integer THEN
   RAISE EXCEPTION '同次采购已有变化，请查看已有订单再添加';
 END IF;
 oid:=lite_buy_single(action,p);
 INSERT INTO lite_purchase_sets(order_id,first_order) VALUES(anchor,group_id) ON CONFLICT DO NOTHING;
 INSERT INTO lite_purchase_sets(order_id,first_order) VALUES(oid,group_id);
 INSERT INTO lite_activity(scope,step,outcome,order_id,info)
 SELECT 'purchase','purchase_link','ok',item,
   jsonb_build_object('first_order',group_id,'related_order',CASE WHEN item=oid THEN anchor ELSE oid END,
     'count',greatest(n,1)+1) FROM unnest(ARRAY[anchor,oid]) item;
 RETURN oid;
END;
$$;

ALTER FUNCTION lite_book_details() RENAME TO lite_book_records;
CREATE FUNCTION lite_book_details() RETURNS jsonb LANGUAGE sql STABLE AS $$
 SELECT lite_book_records()||jsonb_build_object('purchase_sets',
   coalesce((SELECT jsonb_object_agg(order_id,first_order) FROM lite_purchase_sets),'{}'))
$$;
