package main

// shippedProviderNotice is shown before any shipped provider is enabled,
// prompted or not: these definitions fetch public pages whose sites may
// restrict automated access (Airbnb's robots.txt disallows search).
const shippedProviderNotice = "\nThis provider fetches pages from %s. The site's robots.txt or terms may restrict\n" +
	"automated access; by enabling it you accept responsibility for complying with them.\n\n"
