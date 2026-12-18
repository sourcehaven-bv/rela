---
id: RR-TN9WBC9
type: review-response
title: 'A huge page number overflows the offset'
finding: 'The offset is (page-1) times per_page without a bound. A very large page makes a read on the Go path panic and a read on the store path give page 1.'
severity: significant
resolution: 'parseV1Pagination refuses a page whose offset does not fit an integer with 400 invalid_page. The list of remote conflicts keeps answering an empty page, as its test asks. Pinned by TestPagination_RefusesAPageThatOverflows and TestQueryRows_Limits. Also in released routes: BUG-OO17YTB.'
status: addressed
---
