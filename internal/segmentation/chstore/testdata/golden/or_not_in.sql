(lowerUTF8(replaceRegexpAll(normalizeUTF8NFD(replaceAll(replaceAll(replaceAll(trimBoth(city), 'İ', 'i'), 'I', 'i'), 'ı', 'i')), '\\p{Mn}', '')) NOT IN {p0:Array(String)} OR NOT (loyalty_tier IN {p1:Array(String)}))

{
  "p0": "['ankara','izmir']",
  "p1": "['gold','platinum']"
}
