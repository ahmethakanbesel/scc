# Subagent: Read Google Go style guide

- Parent session: [2026-11-30-1443-feature-lists-from-case-txt](../2026-11-30-1443-feature-lists-from-case-txt.md)


## 👤 User

Read the Google Go Style Guide pages: https://google.github.io/styleguide/go/decisions and https://google.github.io/styleguide/go/best-practices (and https://google.github.io/styleguide/go/guide if needed). I need a concise, accurate summary (with short direct quotes where useful) of what they say about: (1) package naming (util/common/helper/models names, repetition/stutter between package and identifiers), (2) package size and how to split code into packages (big vs small packages, organizing by feature/layer), (3) interfaces: where to define them (consumer side vs producer side), returning concrete types, avoiding premature interfaces/mocks, (4) error handling conventions (sentinel errors, wrapping with %w, error structure, where to log), (5) any guidance on receiver/constructor/options, global state, and testing (table-driven tests, test doubles packages). Cite the section names.

**🔧 WebFetch**

```
{
 "url": "https://google.github.io/styleguide/go/decisions",
 "prompt": "Extract the full content relevant to: package naming (util/common/helper/models, stutter/repetition), package size and splitting code into packages, interfaces (consumer vs producer side, returning concrete types, premature interfaces/mocks), error handling (sentinel errors, %w wrapping, error structure, where to log), receivers/constructors/options, global state, testing (table-driven tests, test doubles packages). Quote short exact phrases and give section names."
}
```

**🔧 WebFetch**

```
{
 "url": "https://google.github.io/styleguide/go/best-practices",
 "prompt": "Extract the full content relevant to: package naming (util/common/helper/models, stutter/repetition), package size and splitting code into packages, interfaces (consumer vs producer side, returning concrete types, premature interfaces/mocks), error handling (sentinel errors, %w wrapping, error structure, where to log), receivers/constructors/options, global state, testing (table-driven tests, test doubles packages). Quote short exact phrases and give section names."
}
```
<details><summary>Result</summary>

```
Fetched https://google.github.io/styleguide/go/decisions from a non-preapproved source (HTTP 200 OK, text/html, 123677 characters, truncated to the first 39943, then a model-extracted summary of the rest).
<fetched-web-content>
    Google Style Guides | Style guides for Google-originated open-source projects               

[Google Style Guides](https://google.github.io/styleguide/)
===========================================================

Go Style Decisions
==================

https://google.github.io/styleguide/go/decisions

[Overview](index) | [Guide](guide) | [Decisions](decisions) | [Best practices](best-practices)

**Note:** This is part of a series of documents that outline [Go Style](index) at Google. This document is **[normative](index#normative) but not [canonical](index#canonical)**, and is subordinate to the [core style guide](guide). See [the overview](index#about) for more information.

About
-----

This document contains style decisions intended to unify and provide standard guidance, explanations, and examples for the advice given by the Go readability mentors.

This document is **not exhaustive** and will grow over time. In cases where [the core style guide](guide) contradicts the advice given here, **the style guide takes precedence**, and this document should be updated accordingly.

See [the Overview](https://google.github.io/styleguide/go#about) for the full set of Go Style documents.

The following sections have moved from style decisions to another 
… [44283 more characters]
```
</details>
<details><summary>Result</summary>

```
Fetched https://google.github.io/styleguide/go/best-practices from a non-preapproved source (HTTP 200 OK, text/html, 138261 characters, truncated to the first 39938, then a model-extracted summary of the rest).
<fetched-web-content>
    Google Style Guides | Style guides for Google-originated open-source projects               

[Google Style Guides](https://google.github.io/styleguide/)
===========================================================

Go Style Best Practices
=======================

https://google.github.io/styleguide/go/best-practices

[Overview](index) | [Guide](guide) | [Decisions](decisions) | [Best practices](best-practices)

**Note:** This is part of a series of documents that outline [Go Style](index) at Google. This document is **neither [normative](index#normative) nor [canonical](index#canonical)**, and is an auxiliary document to the [core style guide](guide). See [the overview](index#about) for more information.

About
-----

This file documents **guidance about how to best apply the Go Style Guide**. This guidance is intended for common situations that arise frequently, but may not apply in every circumstance. Where possible, multiple alternative approaches are discussed along with the considerations that go into the decision about when and when not to apply them.

See [the overview](index#about) for the full set of Style Guide documents.

Naming
------

### Function and method names

#### Avoid repetition

When choosing the name for a function or me
… [43541 more characters]
```
</details>

**🔧 WebFetch**

```
{
 "url": "https://google.github.io/styleguide/go/decisions",
 "offset": 39943,
 "prompt": "Return the verbatim text, as close to exact as possible, of any sections on: Interfaces, Receivers, Constructors/options, Global state, Testing (table-driven tests, subtests, test helpers, test packages, test doubles). Include section headings. Skip Literal formatting and other unrelated material."
}
```

**🔧 WebFetch**

```
{
 "url": "https://google.github.io/styleguide/go/best-practices",
 "offset": 39938,
 "prompt": "Return the verbatim text, as close to exact as possible, of the sections on: Error logging, Interfaces (interface ownership, designing effective interfaces, avoid unnecessary interfaces), Global state, Receivers/constructors/options, and Testing (table-driven tests, test doubles, test packages). Include section headings. Skip unrelated material."
}
```
<details><summary>Result</summary>

```
Fetched https://google.github.io/styleguide/go/decisions from a non-preapproved source (HTTP 200 OK, text/html, 123677 characters, truncated to the first 39943 from character 39943, then a model-extracted summary of the rest).
<fetched-web-content>
ther packages.
    
        // https://pkg.go.dev/encoding/csv#Reader
        r := csv.Reader{
          Comma: ',',
          Comment: '#',
          FieldsPerRecord: 4,
        }
        
    
    The position of fields in a struct and the full set of fields (both of which are necessary to get right when field names are omitted) are not usually considered to be part of a struct’s public API; specifying the field name is needed to avoid unnecessary coupling.
    
        r := csv.Reader{',', '#', 4, false, false, false, false}
        
    
*   For package-local types, field names are optional.
    
        okay := Type{42}
        also := internalType{4, 2}
        
    
    Field names should still be used if it makes the code clearer, and it is very common to do so. For example, a struct with a large number of fields should almost always be initialized with field names.
    
        okay := StructWithLotsOfFields{
          field1: 1,
          field2: "two",
          field3: 3.14,
          field4: true,
        }
        
    

#### Matching braces

The closing half of a brace pair should always appear on a line with the same amount of indentation as the opening brace. One-line literals necessarily have this property. When t
… [40950 more characters]
```
</details>
<details><summary>Result</summary>

```
Fetched https://google.github.io/styleguide/go/best-practices from a non-preapproved source (HTTP 200 OK, text/html, 138261 characters, truncated to the first 39938 from character 39938, then a model-extracted summary of the rest).
<fetched-web-content>
ontrol helps avoid logspam.
    
    The downside to this approach, however, is that any logging is written using the caller’s line coordinates.
    
*   Be careful with [PII](https://en.wikipedia.org/wiki/Personal_data). Many log sinks are not appropriate destinations for sensitive end-user information.
    
*   Use `log.Error` sparingly. ERROR level logging causes a flush and is more expensive than lower logging levels. This can have serious performance impact on your code. When deciding between error and warning levels, consider the best practice that messages at the error level should be actionable rather than “more serious” than a warning.
    
*   Inside Google, we have monitoring systems that can be set up for more effective alerting than writing to a log file and hoping someone notices it. This is similar but not identical to the standard library [package `expvar`](https://pkg.go.dev/expvar).
    

#### Custom verbosity levels

Use verbose logging ([`log.V`](https://pkg.go.dev/github.com/golang/glog#V)) to your advantage. Verbose logging can be useful for development and tracing. Establishing a convention around verbosity levels can be helpful. For example:

*   Write a small amount of extra information at `V(1)`
*   T
… [42586 more characters]
```
</details>

**🔧 SubagentHandback**

```
{
 "message": "Summary of the Google Go Style Guide pages, with section names. URLs read: https://google.github.io/styleguide/go/decisions (first chunk verbatim, then a second read at offset 39943; the last part of the Testing section is model-extracted) and https://google.github.io/styleguide/go/best-practices (first chunk verbatim, then a second read at offset 39938; the tail is model-extracted). I did not fetch the core guide (https://google.github.io/styleguide/go/guide). Its Interfaces and Simplicity sections are only cited indirectly by these two pages.\n\nSourcing note: quotes below are short fragments (under 125 characters) from a non-preapproved source. Where a point rests on a model-extracted summary rather than verbatim text, I say so. The best-practices \"Package size\" section was read verbatim; the decisions \"Package names\" and \"Interfaces\" sections were read verbatim. The tail of the decisions \"Testing\" section and the best-practices \"Interfaces\", \"Global state\", \"Testing\" tail were model-extracted, so treat their wording as paraphrase.\n\n**(1) Package naming, and util/common/helper/models, and stutter**\n- decisions, \"Naming > Package names\": package 
… [10739 more characters]
```
<details><summary>Result</summary>

```
{"success":true,"message":"Report delivered to your caller."}
```
</details>
