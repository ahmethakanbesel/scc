(total_orders >= {p0:Float64} AND total_spent BETWEEN {p1:Float64} AND {p2:Float64} AND last_purchase_at IS NOT NULL AND (signup_at IS NULL OR signup_at < {as_of:DateTime64(3, 'UTC')} - toIntervalMonth({p3:UInt16})))

{
  "p0": "3",
  "p1": "100",
  "p2": "2500.5",
  "p3": "2"
}
