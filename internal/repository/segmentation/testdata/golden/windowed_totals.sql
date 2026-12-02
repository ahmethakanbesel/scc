(customer_id IN (SELECT customer_id FROM purchases_v(tenant = {tenant:UUID}) WHERE occurred_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalMonth({p1:UInt16}) GROUP BY customer_id HAVING sum(amount) >= {p0:Float64}) AND customer_id NOT IN (SELECT customer_id FROM purchases_v(tenant = {tenant:UUID}) WHERE occurred_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalDay({p3:UInt16}) GROUP BY customer_id HAVING NOT (count() < {p2:Float64})))

{
  "p0": "250",
  "p1": "1",
  "p2": "3",
  "p3": "30"
}
