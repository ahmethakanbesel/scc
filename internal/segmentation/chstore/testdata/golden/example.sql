(city = {p0:String} AND last_cart_add_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalDay({p1:UInt16}) AND cart_open = {p2:Bool})

{
  "p0": "İstanbul",
  "p1": "30",
  "p2": "true"
}
