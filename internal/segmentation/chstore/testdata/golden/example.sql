(lowerUTF8(replaceRegexpAll(normalizeUTF8NFD(replaceAll(replaceAll(replaceAll(trimBoth(city), 'İ', 'i'), 'I', 'i'), 'ı', 'i')), '\\p{Mn}', '')) = {p0:String} AND last_cart_add_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalDay({p1:UInt16}) AND cart_open = {p2:Bool})

{
  "p0": "istanbul",
  "p1": "30",
  "p2": "true"
}
