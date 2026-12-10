//go:build ios || android

package main

import "errors"

// A phone pairs with a Hub; it does not host one (hubhost.go).

func setHubHosting(bool) {}
func stopHubHosting()    {}
func hubAfterChange()    {}

func hubOfferRoutes() ([]string, string, error) {
	return nil, "", errors.New("a phone pairs with a Hub; it is not one")
}

func liveSessions() map[string]string { return nil }

// hubRelayChanged: no Hub here to apply it to.
func hubRelayChanged() {}

// hubRelayLimit reports no local relay limit because a phone hosts no Hub.
func hubRelayLimit() bool { return false }
