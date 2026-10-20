package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPromptRoutingCustomerIdentityIgnoresNewConversations(t *testing.T) {
	for _, test := range []struct{ name, first, next, other, source string }{
		{"safety id", `{"safety_identifier":"customer-a","conversation":"one"}`, `{"safety_identifier":"customer-a","conversation":"two"}`, `{"safety_identifier":"customer-b"}`, "safety_identifier"},
		{"user", `{"user":"customer-a","session_id":"one"}`, `{"user":"customer-a","session_id":"two"}`, `{"user":"customer-b"}`, "user"},
		{"metadata", `{"metadata":{"user_id":"customer-a","session_id":"one"}}`, `{"metadata":{"user_id":"customer-a","session_id":"two"}}`, `{"metadata":{"user_id":"customer-b"}}`, "metadata.user_id"},
		{"missing identity", `{"prompt_cache_key":"one","session_id":"one"}`, `{"prompt_cache_key":"two","session_id":"two"}`, "", "account"},
		{"session-bearing metadata", `{"metadata":{"user_id":"user_device_account__session_one"}}`, `{"metadata":{"user_id":"user_device_account__session_two"}}`, "", "account"},
		{"metadata account", `{"metadata":{"user_id":"user_device_account_account-a_session_one"}}`, `{"metadata":{"user_id":"user_device_account_account-a_session_two"}}`, `{"metadata":{"user_id":"user_device_account_account-b_session_three"}}`, "metadata.account_id"},
		{"metadata JSON account", `{"metadata":{"user_id":"{\"account_uuid\":\"account-a\",\"session_id\":\"one\"}"}}`, `{"metadata":{"user_id":"{\"account_uuid\":\"account-a\",\"session_id\":\"two\"}"}}`, `{"metadata":{"user_id":"{\"account_uuid\":\"account-b\",\"session_id\":\"three\"}"}}`, "metadata.account_id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source, first := promptRoutingCustomerIdentity([]byte(test.first))
			nextSource, next := promptRoutingCustomerIdentity([]byte(test.next))
			assert.Equal(t, test.source, source)
			assert.Equal(t, source, nextSource)
			assert.Equal(t, first, next, "a new conversation must not grant another allowance")
			assert.Len(t, first, 64)
			if test.other != "" {
				_, other := promptRoutingCustomerIdentity([]byte(test.other))
				assert.NotEqual(t, first, other, "different claimed customers keep separate budgets")
			}
		})
	}
}
