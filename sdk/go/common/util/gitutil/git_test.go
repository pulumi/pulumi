// Copyright 2016, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package gitutil

import (
	"crypto/ed25519"
	crand "crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/blang/semver"
	git "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/transport"
	"github.com/go-git/go-git/v6/plumbing/transport/http"
	gitssh "github.com/go-git/go-git/v6/plumbing/transport/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/net/nettest"

	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	ptesting "github.com/pulumi/pulumi/sdk/v3/go/common/testing"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
)

func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		// These tests are skipped as part of enabling running unit tests on windows and MacOS in
		// https://github.com/pulumi/pulumi/pull/19653. These tests currently fail on Windows, and
		// re-enabling them is left as future work.
		// TODO[pulumi/pulumi#19675]: Re-enable tests on windows once they are fixed.
		fmt.Println("Skip tests on windows until they are fixed")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestGetGitRepositoryWithWorktreeConfigExtension is a regression test for
// https://github.com/pulumi/pulumi/issues/23522: repositories that enable the
// worktreeConfig extension (e.g. on Azure DevOps) must be openable by
// GetGitRepository.
func TestGetGitRepositoryWithWorktreeConfigExtension(t *testing.T) {
	t.Parallel()

	// The extension is rejected on its presence, not its value, so exercise both
	// "true" and "false".
	for _, value := range []string{"true", "false"} {
		t.Run("worktreeConfig="+value, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			_, err := git.PlainInit(dir, false)
			require.NoError(t, err)

			// PlainInit writes core.repositoryformatversion = 0; append the
			// worktreeConfig extension to reproduce the customer's config.
			configPath := filepath.Join(dir, ".git", "config")
			f, err := os.OpenFile(configPath, os.O_APPEND|os.O_WRONLY, 0o600)
			require.NoError(t, err)
			_, err = f.WriteString("[extensions]\n\tworktreeConfig = " + value + "\n")
			require.NoError(t, err)
			require.NoError(t, f.Close())

			repo, err := GetGitRepository(dir)
			require.NoError(t, err)
			require.NotNil(t, repo)
		})
	}
}

func TestParseGitRepoURL(t *testing.T) {
	t.Parallel()

	test := func(expectedURL, expectedURLPath string, rawurl string) {
		actualURL, actualURLPath, err := ParseGitRepoURL(rawurl)
		require.NoError(t, err)
		assert.Equal(t, expectedURL, actualURL)
		assert.Equal(t, expectedURLPath, actualURLPath)
	}

	// Azure DevOps.
	{
		// Azure DevOps uses a different scheme for URLs.
		// specifying a subdir and git ref is not currently supported.
		{
			url := "https://dev.azure.com/account-name/project-name/_git/repo-name"
			test(url, "", url)
		}

		{
			url := "https://dev.azure.com/tree/tree/_git/repo-name"
			test(url, "", url)
		}
	}

	// GitHub.
	pre := "https://github.com/pulumi/templates"
	exp := pre + ".git"
	test(exp, "", pre+".git")
	test(exp, "", pre)
	test(exp, "", pre+"/")
	test(exp, "templates", pre+"/templates")
	test(exp, "templates", pre+"/templates/")
	test(exp, "templates/javascript", pre+"/templates/javascript")
	test(exp, "templates/javascript", pre+"/templates/javascript/")
	test(exp, "tree/master/templates", pre+"/tree/master/templates")
	test(exp, "tree/master/templates/python", pre+"/tree/master/templates/python")
	test(exp, "tree/929b6e4c5c39196ae2482b318f145e0d765e9608/templates",
		pre+"/tree/929b6e4c5c39196ae2482b318f145e0d765e9608/templates")
	test(exp, "tree/929b6e4c5c39196ae2482b318f145e0d765e9608/templates/python",
		pre+"/tree/929b6e4c5c39196ae2482b318f145e0d765e9608/templates/python")

	// Gists.
	pre = "https://gist.github.com/user/1c8c6e43daf20924287c0d476e17de9a"
	exp = "https://gist.github.com/1c8c6e43daf20924287c0d476e17de9a.git"
	test(exp, "", pre)
	test(exp, "", pre+"/")

	// GitLab.
	pre = "https://gitlab.com/my-org/proj/subproj/doot.git/poc/waka-waka"
	exp = "https://gitlab.com/my-org/proj/subproj/doot.git"
	test(exp, "poc/waka-waka", pre)
	test(exp, "poc/waka-waka", pre+"/")
	pre = "https://gitlab.com/pulumi/platform/templates.git/templates/javascript"
	exp = "https://gitlab.com/pulumi/platform/templates.git"
	test(exp, "templates/javascript", pre)
	test(exp, "templates/javascript", pre+"///")
	pre = "https://gitlab.com/a/b/c/d/e/f/g/finally.git/1/2/3/4/5"
	exp = "https://gitlab.com/a/b/c/d/e/f/g/finally.git"
	test(exp, "1/2/3/4/5", pre)
	test(exp, "1/2/3/4/5", pre+"/")
	pre = "https://gitlab.com/dotgit/.git.git"
	exp = "https://gitlab.com/dotgit/.git.git"
	test(exp, "", pre)
	test(exp, "foobar", pre+"/foobar")
	pre = "https://user1:12345@gitlab.com/proj/finally.git"
	exp = "https://user1:12345@gitlab.com/proj/finally.git"
	test(exp, "", pre)
	test(exp, "foobar", pre+"/foobar")
	pre = "https://user1@gitlab.com/proj/finally.git"
	exp = "https://user1@gitlab.com/proj/finally.git"
	test(exp, "", pre)
	test(exp, "foobar", pre+"/foobar")
	pre = "https://user1:12345@gitlab.com/proj/finally"
	exp = pre + ".git"
	test(exp, "", pre)
	test(exp, "foobar", pre+"/foobar")

	// SSH URLs.
	pre = "git@github.com:acmecorp/templates"
	exp = "ssh://git@github.com/acmecorp/templates.git"
	test(exp, "", pre)
	test(exp, "", pre+"/")
	pre = "ssh://git@github.com/acmecorp/templates"
	exp = "ssh://git@github.com/acmecorp/templates.git"
	test(exp, "", pre)
	test(exp, "", pre+"/")
	pre = "git@github.com:acmecorp/templates/website"
	exp = "ssh://git@github.com/acmecorp/templates.git"
	test(exp, "website", pre)
	test(exp, "website", pre+"/")
	pre = "git@github.com:acmecorp/templates/somewhere/in/there/is/a/website"
	exp = "ssh://git@github.com/acmecorp/templates.git"
	test(exp, "somewhere/in/there/is/a/website", pre)
	test(exp, "somewhere/in/there/is/a/website", pre+"/")
	pre = "gitolite@acmecorp.com:acmecorp/templates/somewhere/in/there/is/a/website"
	exp = "ssh://gitolite@acmecorp.com/acmecorp/templates.git"
	test(exp, "somewhere/in/there/is/a/website", pre)
	test(exp, "somewhere/in/there/is/a/website", pre+"/")

	testError := func(rawurl string, expectedError string) {
		_, _, err := ParseGitRepoURL(rawurl)
		assert.EqualError(t, err, expectedError)
	}

	// No owner.
	testError("https://github.com", "invalid Git URL")
	testError("https://github.com/", "invalid Git URL")
	testError("git@github.com", "invalid URL scheme: ")
	testError("git@github.com/", "invalid URL scheme: ")
	testError("ssh://git@github.com", "invalid Git URL")
	testError("ssh://git@github.com/", "invalid Git URL")

	// No repo.
	testError("https://github.com/pulumi", "invalid Git URL")
	testError("https://github.com/pulumi/", "invalid Git URL; no repository")
	testError("git@github.com:pulumi", "invalid Git URL")
	testError("git@github.com:pulumi/", "invalid Git URL; no repository")
	testError("ssh://git@github.com/pulumi", "invalid Git URL")
	testError("ssh://git@github.com/pulumi/", "invalid Git URL; no repository")

	// Not HTTPS.
	testError("http://github.com/pulumi/templates.git", "invalid URL scheme: http")
	testError("http://github.com/pulumi/templates", "invalid URL scheme: http")
}

func TestGetGitReferenceNameOrHashAndSubDirectory(t *testing.T) {
	t.Parallel()

	e := ptesting.NewEnvironment(t)
	defer e.DeleteIfNotFailed()

	// Create local test repository.
	repoPath := filepath.Join(e.RootPath, "repo")
	err := os.MkdirAll(repoPath, os.ModePerm)
	require.NoError(e, err, "making repo dir %s", repoPath)
	e.CWD = repoPath
	createTestRepo(e)

	// Create temp directory to clone to.
	cloneDir := filepath.Join(e.RootPath, "temp")
	err = os.MkdirAll(cloneDir, os.ModePerm)
	require.NoError(e, err, "making clone dir %s", cloneDir)

	test := func(expectedHashOrBranch string, expectedSubDirectory string, urlPath string) {
		ref, hash, subDirectory, err := GetGitReferenceNameOrHashAndSubDirectory(repoPath, urlPath)
		require.NoError(t, err)

		if ref != "" {
			assert.True(t, hash.IsZero())
			shortNameWithoutOrigin := strings.TrimPrefix(ref.Short(), "origin/")
			assert.Equal(t, expectedHashOrBranch, shortNameWithoutOrigin)
		} else {
			assert.False(t, hash.IsZero())
			assert.Equal(t, expectedHashOrBranch, hash.String())
		}

		assert.Equal(t, expectedSubDirectory, subDirectory)
	}

	// No ref or path.
	test("HEAD", "", "")
	test("HEAD", "", "/")

	// No "tree" path component.
	test("HEAD", "foo", "foo")
	test("HEAD", "foo", "foo/")
	test("HEAD", "content/foo", "content/foo")
	test("HEAD", "content/foo", "content/foo/")

	// master.
	test("master", "", "tree/master")
	test("master", "", "tree/master/")
	test("master", "foo", "tree/master/foo")
	test("master", "foo", "tree/master/foo/")
	test("master", "content/foo", "tree/master/content/foo")
	test("master", "content/foo", "tree/master/content/foo/")

	// HEAD.
	test("HEAD", "", "tree/HEAD")
	test("HEAD", "", "tree/HEAD/")
	test("HEAD", "foo", "tree/HEAD/foo")
	test("HEAD", "foo", "tree/HEAD/foo/")
	test("HEAD", "content/foo", "tree/HEAD/content/foo")
	test("HEAD", "content/foo", "tree/HEAD/content/foo/")

	// Tag.
	test("my", "", "tree/my")
	test("my", "", "tree/my/")
	test("my", "foo", "tree/my/foo")
	test("my", "foo", "tree/my/foo/")

	// Commit SHA.
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076")
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076/")
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "foo",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076/foo")
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "foo",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076/foo/")
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "content/foo",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076/content/foo")
	test("2ba6921f3163493809bcbb0ec7283a0446048076", "content/foo",
		"tree/2ba6921f3163493809bcbb0ec7283a0446048076/content/foo/")

	// The longest ref is matched, so we should get "my/content" as the expected ref
	// and "foo" as the path (instead of "my" and "content/foo").
	test("my/content", "foo", "tree/my/content/foo")
	test("my/content", "foo", "tree/my/content/foo/")

	testError := func(urlPath string, expectedError string) {
		_, _, _, err := GetGitReferenceNameOrHashAndSubDirectory(repoPath, urlPath)
		assert.EqualError(t, err, expectedError)
	}

	// No ref specified.
	testError("tree", "invalid Git URL")
	testError("tree/", "invalid Git URL")

	// Invalid casing.
	testError("tree/Master", "invalid Git URL")
	testError("tree/head", "invalid Git URL")
	testError("tree/My", "invalid Git URL")

	// Path components cannot contain "." or "..".
	testError(".", "invalid Git URL")
	testError("./", "invalid Git URL")
	testError("..", "invalid Git URL")
	testError("../", "invalid Git URL")
	testError("foo/.", "invalid Git URL")
	testError("foo/./", "invalid Git URL")
	testError("foo/..", "invalid Git URL")
	testError("foo/../", "invalid Git URL")
	testError("content/./foo", "invalid Git URL")
	testError("content/./foo/", "invalid Git URL")
	testError("content/../foo", "invalid Git URL")
	testError("content/../foo/", "invalid Git URL")
}

func createTestRepo(e *ptesting.Environment) {
	e.RunCommand("git", "init", "-b", "master")
	e.RunCommand("git", "config", "user.name", "test")
	e.RunCommand("git", "config", "user.email", "test@test.org")

	e.WriteTestFile("README.md", "test repo")
	e.RunCommand("git", "add", "*")
	e.RunCommand("git", "commit", "-m", "'Initial commit'")

	e.WriteTestFile("foo/bar.md", "foo-bar.md")
	e.RunCommand("git", "add", "*")
	e.RunCommand("git", "commit", "-m", "'foo dir'")

	e.WriteTestFile("content/foo/bar.md", "content-foo-bar.md")
	e.RunCommand("git", "add", "*")
	e.RunCommand("git", "commit", "-m", "'content-foo dir'")

	e.RunCommand("git", "branch", "my/content")
	e.RunCommand("git", "tag", "my")
}

func TestTryGetVCSInfoFromSSHRemote(t *testing.T) {
	t.Parallel()

	gitTests := []struct {
		Remote      string
		WantVCSInfo *VCSInfo
	}{
		// SSH remotes
		{
			"git@gitlab.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitLabHostName},
		},
		{
			"git@github.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitHubHostName},
		},
		{
			"git@bitbucket.org:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: BitbucketHostName},
		},
		{
			"git@ssh.dev.azure.com:v3/owner-name/project/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "project/_git/repo-name", Kind: AzureDevOpsHostName},
		},
		{
			"git@gitlab.com:owner-name/group/sub-group/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "group/sub-group/repo-name", Kind: GitLabHostName},
		},
		{
			"git@github.foo.acme.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.foo.acme.com"},
		},
		{
			"git@github.foo.acme.org:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.foo.acme.org"},
		},
		{
			"git@github.foo-acme.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.foo-acme.com"},
		},
		{
			"git@github.foo-acme.org:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.foo-acme.org"},
		},
		{
			"git@git.foo-acme.net:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "git.foo-acme.net"},
		},

		// HTTPS remotes
		{
			"https://gitlab-ci-token:dummytoken@gitlab.com/owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitLabHostName},
		},
		{
			"https://github.com/owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitHubHostName},
		},
		{
			"https://ploke@bitbucket.org/owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: BitbucketHostName},
		},
		{
			"https://user@dev.azure.com/owner-name/project/_git/repo-name",
			&VCSInfo{Owner: "owner-name", Repo: "project/_git/repo-name", Kind: AzureDevOpsHostName},
		},
		{
			"https://owner-name.visualstudio.com/project/_git/repo-name",
			&VCSInfo{Owner: "owner-name", Repo: "project/_git/repo-name", Kind: AzureDevOpsHostName},
		},

		// Unknown or bad remotes
		{"", nil},
		{"asdf", nil},
		{"invalid ://../remote-url", nil},
		{"svn:something.com/owner/repo", nil},
		{"https://bitbucket.org/foo.git", nil},
		{"git@github.foo.acme.bad-tld:owner-name/repo-name.git", nil},
		{
			"git@github.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitHubHostName},
		},
		{
			"git@github.enterprise.example.com:owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.enterprise.example.com"},
		},
		{
			"https://github.com/owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: GitHubHostName},
		},
		{
			"https://github.enterprise.example.com/owner-name/repo-name.git",
			&VCSInfo{Owner: "owner-name", Repo: "repo-name", Kind: "github.enterprise.example.com"},
		},
	}

	for _, test := range gitTests {
		got, err := TryGetVCSInfo(test.Remote)
		// Only assert the returned error if we don't expect to get an error.
		if test.WantVCSInfo != nil {
			require.NoError(t, err)
		}
		assert.Equal(t, test.WantVCSInfo, got)
	}
}

// mockSSHConfig allows tests to mock SSH key paths.
type mockSSHConfig struct {
	path          string
	identityAgent string
	err           error
}

// GetKeyPath returns a canned response for SSH config.
func (c *mockSSHConfig) GetStrict(host, key string) (string, error) {
	if key == "IdentityAgent" {
		return c.identityAgent, c.err
	}
	return c.path, c.err
}

func TestApplyInsteadOf(t *testing.T) {
	t.Parallel()

	rules := []*config.URL{
		{Name: "git@github.com:", InsteadOfs: []string{"https://github.com/"}},
		{Name: "git@work:pulumi/", InsteadOfs: []string{"https://github.com/pulumi/"}},
	}

	assert.Equal(t, "git@github.com:other/repo.git",
		applyInsteadOf("https://github.com/other/repo.git", rules))
	assert.Equal(t, "git@work:pulumi/pulumi.git",
		applyInsteadOf("https://github.com/pulumi/pulumi.git", rules))
	assert.Equal(t, "https://gitlab.com/a/b.git", applyInsteadOf("https://gitlab.com/a/b.git", rules))
	assert.Equal(t, "https://github.com/a/b.git", applyInsteadOf("https://github.com/a/b.git", nil))
}

// startTestSSHAgent serves an in-process SSH agent holding the given key on a
// Unix socket and returns the socket path.
func startTestSSHAgent(t *testing.T, key any) string {
	t.Helper()

	keyring := agent.NewKeyring()
	require.NoError(t, keyring.Add(agent.AddedKey{PrivateKey: key}))

	// nettest picks a short path; t.TempDir() can exceed the Unix socket path limit on macOS.
	l, err := nettest.NewLocalListener("unix")
	require.NoError(t, err)
	t.Cleanup(func() { contract.IgnoreClose(l) })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer contract.IgnoreClose(conn)
				_ = agent.ServeAgent(keyring, conn)
			}()
		}
	}()

	return l.Addr().String()
}

//nolint:paralleltest // subtests use t.Setenv
func TestGetSSHAgentAuth(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("IdentityAgent Unix sockets are not used on Windows")
	}

	_, key, err := ed25519.GenerateKey(crand.Reader)
	require.NoError(t, err)
	pub, err := ssh.NewPublicKey(key.Public())
	require.NoError(t, err)

	// Signing happens after the callback returns, so the connection must stay open.
	requireAgentKey := func(t *testing.T, auth *gitssh.PublicKeysCallback) {
		t.Helper()
		require.NotNil(t, auth)
		assert.Equal(t, "git", auth.User)

		signers, err := auth.Callback()
		require.NoError(t, err)
		require.Len(t, signers, 1)
		assert.Equal(t, pub.Marshal(), signers[0].PublicKey().Marshal())

		data := []byte("data to sign")
		sig, err := signers[0].Sign(crand.Reader, data)
		require.NoError(t, err)
		require.NoError(t, pub.Verify(data, sig))
	}

	t.Run("socket path", func(t *testing.T) {
		socketPath := startTestSSHAgent(t, key)
		dir, name := filepath.Split(socketPath)
		t.Setenv("HOME", dir)
		t.Setenv("TEST_AGENT_DIR", dir)

		identityAgents := []string{socketPath, "~/" + name, "$TEST_AGENT_DIR/" + name, "${TEST_AGENT_DIR}/" + name}
		for _, identityAgent := range identityAgents {
			auth, err := getSSHAgentAuth("git", "github.com", &mockSSHConfig{identityAgent: identityAgent})
			require.NoError(t, err, identityAgent)
			requireAgentKey(t, auth)
		}
	})

	t.Run("falls back to SSH_AUTH_SOCK", func(t *testing.T) {
		t.Setenv("SSH_AUTH_SOCK", startTestSSHAgent(t, key))
		missing := filepath.Join(t.TempDir(), "missing.sock")

		// Unset, explicit, disabled, unreachable and invalid IdentityAgent values.
		for _, identityAgent := range []string{"", "SSH_AUTH_SOCK", "none", missing, "~user/agent.sock"} {
			auth, err := getSSHAgentAuth("git", "github.com", &mockSSHConfig{identityAgent: identityAgent})
			require.NoError(t, err, identityAgent)
			requireAgentKey(t, auth)
		}
	})

	t.Run("used by Parse when no key file is usable", func(t *testing.T) {
		ptesting.Unsetenv(t, "SSH_AUTH_SOCK")

		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{
				path:          filepath.Join(t.TempDir(), "missing-key"),
				identityAgent: startTestSSHAgent(t, key),
			},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		require.NoError(t, err)
		callback, ok := auth.(sshAuth).auth.(*gitssh.PublicKeysCallback)
		require.True(t, ok)
		requireAgentKey(t, callback)
		assert.Contains(t, parser.sshKeys, "github.com")
	})
}

func TestParseAuthURL(t *testing.T) {
	//nolint: gosec
	generateSSHKey := func(t *testing.T, passphrase string) string {
		r := rand.New(rand.NewSource(0))
		key, err := rsa.GenerateKey(r, 1024)
		require.NoError(t, err)

		block := &pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: x509.MarshalPKCS1PrivateKey(key),
		}

		if passphrase != "" {
			//nolint: staticcheck
			block, err = x509.EncryptPEMBlock(r, block.Type, block.Bytes, []byte(passphrase), x509.PEMCipherAES256)
			require.NoError(t, err)
		}

		path := filepath.Join(t.TempDir(), "test-key")
		err = os.WriteFile(path, pem.EncodeToMemory(block), 0o600)
		require.NoError(t, err)

		return path
	}

	t.Run("with no auth", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GITLAB_TOKEN", "")
		t.Setenv("AZURE_DEV_OPS_TOKEN", "")
		t.Setenv("BITBUCKET_TOKEN", "")
		t.Setenv("GENERIC_VCS_TOKEN", "")

		_, auth, err := getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Nil(t, auth)
	})

	t.Run("with basic auth user", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GITLAB_TOKEN", "")

		url, auth, err := getAuthForURL("http://user@github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "user"}}, auth)
		assert.Equal(t, "http://github.com/pulumi/templates", url)
	})

	t.Run("with basic auth user/password", func(t *testing.T) {
		t.Parallel()
		url, auth, err := getAuthForURL("http://user:password@github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "user", Password: "password"}}, auth)
		assert.Equal(t, "http://github.com/pulumi/templates", url)
	})

	t.Run("with GITHUB_TOKEN set in environment", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "token-1")
		expected := httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "token-1"}}

		_, auth, err := getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		_, auth, err = getAuthForURL("http://github.enterprise.example.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		_, auth, err = getAuthForURL("http://gitlab.com/pulumi/templates")
		require.NoError(t, err)
		assert.Nil(t, auth)
	})

	t.Run("with GITLAB_TOKEN set in environment", func(t *testing.T) {
		t.Setenv("GITLAB_TOKEN", "token-1")
		t.Setenv("GITHUB_TOKEN", "")
		expected := httpAuth{&http.BasicAuth{Username: "oauth2", Password: "token-1"}}

		_, auth, err := getAuthForURL("http://gitlab.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		_, auth, err = getAuthForURL("http://gitlab.enterprise.example.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		_, auth, err = getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Nil(t, auth)
	})

	t.Run("with AZURE_DEV_OPS_TOKEN set in environment", func(t *testing.T) {
		t.Setenv("AZURE_DEV_OPS_TOKEN", "token-1")
		t.Setenv("GITHUB_TOKEN", "")
		expected := httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "token-1"}}

		_, auth, err := getAuthForURL("http://dev.azure.com/org/project/_git/repo")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		// Also works with legacy visualstudio.com URLs.
		_, auth, err = getAuthForURL("http://org.visualstudio.com/project/_git/repo")
		require.NoError(t, err)
		assert.Equal(t, expected, auth)

		// Does not leak to non-ADO URLs.
		_, auth, err = getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Nil(t, auth)
	})

	t.Run("with BITBUCKET_TOKEN set in environment", func(t *testing.T) {
		t.Setenv("BITBUCKET_TOKEN", "token-1")
		t.Setenv("GITHUB_TOKEN", "")
		_, auth, err := getAuthForURL("http://bitbucket.org/team/repo")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "x-token-auth", Password: "token-1"}}, auth)

		// Does not leak to non-Bitbucket URLs.
		_, auth, err = getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Nil(t, auth)
	})

	t.Run("provider tokens are not sent to hosts named only in the path or query", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "token-1")
		t.Setenv("GITLAB_TOKEN", "token-2")
		t.Setenv("AZURE_DEV_OPS_TOKEN", "token-3")
		t.Setenv("BITBUCKET_TOKEN", "token-4")
		t.Setenv("GENERIC_VCS_TOKEN", "")
		t.Setenv("GIT_USERNAME", "")
		t.Setenv("GIT_PASSWORD", "")

		for _, rawurl := range []string{
			"https://example.com/github/templates.git",
			"https://example.com/templates.git?mirror=gitlab",
			"https://example.com/dev.azure.com/acme/_git/templates",
			"https://example.com/bitbucket/templates.git",
			"https://example.com/visualstudio.com/acme/_git/templates",
		} {
			_, auth, err := getAuthForURL(rawurl)
			require.NoError(t, err, rawurl)
			assert.Nil(t, auth, "%s must not be sent a provider token", rawurl)
		}
	})

	t.Run("provider tokens still reach hosts that carry the provider name", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "token-1")
		t.Setenv("GENERIC_VCS_TOKEN", "")
		t.Setenv("GIT_USERNAME", "")
		t.Setenv("GIT_PASSWORD", "")

		expected := httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "token-1"}}
		for _, rawurl := range []string{
			"https://api.github.com/acme/templates.git",
			"https://github.enterprise.example.com/acme/templates.git",
			"https://acmegithub.example.com/acme/templates.git",
		} {
			_, auth, err := getAuthForURL(rawurl)
			require.NoError(t, err, rawurl)
			assert.Equal(t, expected, auth, rawurl)
		}
	})

	t.Run("with GENERIC_VCS_TOKEN set in environment", func(t *testing.T) {
		t.Setenv("GENERIC_VCS_TOKEN", "token-1")
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GITLAB_TOKEN", "")
		t.Setenv("AZURE_DEV_OPS_TOKEN", "")
		t.Setenv("BITBUCKET_TOKEN", "")

		// Generic token is used as a fallback for unknown hosts.
		_, auth, err := getAuthForURL("http://git.example.com/org/repo")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "token-1"}}, auth)
	})

	t.Run("provider-specific token takes precedence over GENERIC_VCS_TOKEN", func(t *testing.T) {
		t.Setenv("GENERIC_VCS_TOKEN", "generic")
		t.Setenv("GITHUB_TOKEN", "github")
		_, auth, err := getAuthForURL("http://github.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "github"}}, auth)
	})

	t.Run("with GIT_USERNAME/GIT_PASSWORD set in environment", func(t *testing.T) {
		t.Setenv("GIT_USERNAME", "user")
		t.Setenv("GIT_PASSWORD", "password")
		_, auth, err := getAuthForURL("http://example.com/pulumi/templates")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "user", Password: "password"}}, auth)
	})

	t.Run("with passphrase-protected key and environment variable", func(t *testing.T) {
		passphrase := "foobar"
		t.Setenv(env.GitSSHPassphrase.Var().Name(), passphrase)

		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{path: generateSSHKey(t, passphrase)},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		require.NoError(t, err)
		expectedKeys, err := getSSHPublicKeys("git", "github.com", parser.sshConfig)
		require.NoError(t, err)
		assert.Equal(t, sshAuth{expectedKeys}, auth)
		assert.Contains(t, parser.sshKeys, "github.com")
	})

	t.Run("with passphrase-protected key and wrong environment variable (agent available)", func(t *testing.T) {
		l, err := nettest.NewLocalListener("unix")
		defer contract.IgnoreClose(l)
		require.NoError(t, err)

		t.Setenv(env.GitSSHPassphrase.Var().Name(), "incorrect passphrase")
		t.Setenv("SSH_AUTH_SOCK", l.Addr().String())

		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{path: generateSSHKey(t, "correct passphrase")},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		// This isn't an error because the connection should fall back to the
		// SSH agent for auth.
		require.NoError(t, err)
		require.NotNil(t, auth)
	})

	t.Run("with passphrase-protected key and wrong environment variable (agent unavailable)", func(t *testing.T) {
		t.Setenv(env.GitSSHPassphrase.Var().Name(), "incorrect passphrase")
		ptesting.Unsetenv(t, "SSH_AUTH_SOCK")

		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{path: generateSSHKey(t, "correct passphrase")},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		assert.ErrorContains(t, err, "SSH_AUTH_SOCK not-specified")
		assert.Nil(t, auth)
	})

	t.Run("with memoized auth", func(t *testing.T) {
		t.Parallel()
		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{err: errors.New("should not be called")},
			sshKeys: map[string]clientOption{
				"github.com": httpAuth{&http.BasicAuth{Username: "foo"}},
			},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		require.NoError(t, err)
		assert.Equal(t, httpAuth{&http.BasicAuth{Username: "foo"}}, auth)
	})

	t.Run("Don't cache on error", func(t *testing.T) {
		// Regression test for https://github.com/pulumi/pulumi/issues/16637
		t.Setenv(env.GitSSHPassphrase.Var().Name(), "incorrect passphrase")
		ptesting.Unsetenv(t, "SSH_AUTH_SOCK")

		parser := urlAuthParser{
			sshConfig: &mockSSHConfig{path: generateSSHKey(t, "correct passphrase")},
		}

		_, auth, err := parser.Parse("git@github.com:pulumi/templates.git")
		assert.ErrorContains(t, err, "SSH_AUTH_SOCK not-specified")
		assert.Nil(t, auth)

		// Retry, should still fail.
		_, auth, err = parser.Parse("git@github.com:pulumi/templates.git")
		assert.ErrorContains(t, err, "SSH_AUTH_SOCK not-specified")
		assert.Nil(t, auth)
	})
}

func TestGitCloneAndCheckoutRevision(t *testing.T) {
	t.Parallel()

	// Check that we can clone a repository and checkout a
	// specific revision.  We use a test repository that contains
	// a single file, "test".  It has two revisions, the initial
	// commit, where the file contains "initial", and the HEAD
	// commit, where the file contains "HEAD".  So just cloning
	// the repo should result in "HEAD", while checking out the
	// initial commit should result in "initial".
	cases := []struct {
		name            string
		revision        plumbing.Revision
		expectedContent string
		expectedError   string
	}{
		{
			name:            "full-hash",
			revision:        plumbing.Revision("c9bcda983f3078cf622b02acc625f6a2127f4e0a"),
			expectedContent: "initial\n",
		},
		{
			name:            "short-hash",
			revision:        plumbing.Revision("c9bcda"),
			expectedContent: "initial\n",
		},
		{
			name:            "full-hash",
			revision:        plumbing.Revision("HEAD"),
			expectedContent: "HEAD\n",
		},
		{
			name:          "unknown-revision",
			revision:      plumbing.Revision("deadbeef"),
			expectedError: "reference not found",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()

			err := GitCloneAndCheckoutRevision(t.Context(), "testdata/revision-test.git", c.revision, dir)
			if c.expectedError != "" {
				require.ErrorContains(t, err, c.expectedError)
				return
			}
			require.NoError(t, err)
			content, err := os.ReadFile(filepath.Join(dir, "test"))
			if err != nil {
				panic(err)
			}
			assert.Equal(t, c.expectedContent, string(content))
		})
	}
}

// TestGitCloneOrPullThroughAbsoluteSymlink is a regression test for
// https://github.com/pulumi/pulumi/issues/24286: cloning into a path that
// traverses a symlink with an absolute target (e.g. a home directory
// symlinked to an NFS mount) must work. go-git v6 accesses local paths
// through os.Root, which rejects absolute symlink targets.
func TestGitCloneOrPullThroughAbsoluteSymlink(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	real := filepath.Join(base, "real")
	require.NoError(t, os.Mkdir(real, 0o755))
	link := filepath.Join(base, "link")
	require.NoError(t, os.Symlink(real, link))
	dest := filepath.Join(link, "templates")

	ref := plumbing.NewBranchReferenceName("main")

	// Clone, then run again to exercise the pull path.
	require.NoError(t, GitCloneOrPull(t.Context(), "testdata/revision-test.git", ref, dest, false))
	require.NoError(t, GitCloneOrPull(t.Context(), "testdata/revision-test.git", ref, dest, false))

	content, err := os.ReadFile(filepath.Join(dest, "test"))
	require.NoError(t, err)
	assert.Equal(t, "HEAD\n", string(content))
}

func TestGetLatestTagOrHash(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		expected semver.Version
		dataDir  string
	}{
		{
			name:     "no tags",
			expected: semver.MustParse("0.0.0-x044e5858f018bd6fa666da9adbff645f581fb91b"),
			dataDir:  "testdata/commit-only.git",
		},
		{
			name:     "tags",
			expected: semver.MustParse("0.1.1"),
			dataDir:  "testdata/tags.git",
		},
		{
			name:     "alpha version",
			expected: semver.MustParse("0.1.0-alpha"),
			dataDir:  "testdata/alpha-tag.git",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := GetLatestTagOrHash(t.Context(), c.dataDir)
			require.NoError(t, err)
			assert.Equal(t, c.expected.String(), v.String())
		})
	}
}

func TestWithCredentialsHint(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		endpoint    string
		err         error
		contains    []string
		notContains []string
	}{
		{
			name:     "github auth required names GITHUB_TOKEN",
			endpoint: "https://github.com/acme/private.git",
			err:      transport.ErrAuthenticationRequired,
			contains: []string{"GITHUB_TOKEN", "insteadOf"},
		},
		{
			name:     "gitlab authorization failed names GITLAB_TOKEN",
			endpoint: "https://gitlab.com/acme/private.git",
			err:      transport.ErrAuthorizationFailed,
			contains: []string{"GITLAB_TOKEN"},
		},
		{
			name:     "azure devops repository not found names AZURE_DEV_OPS_TOKEN",
			endpoint: "https://dev.azure.com/acme/project/_git/private",
			err:      transport.ErrRepositoryNotFound,
			contains: []string{"AZURE_DEV_OPS_TOKEN"},
		},
		{
			name:     "bitbucket auth required names BITBUCKET_TOKEN",
			endpoint: "https://bitbucket.org/acme/private.git",
			err:      transport.ErrAuthenticationRequired,
			contains: []string{"BITBUCKET_TOKEN"},
		},
		{
			name:        "unknown host names the generic options",
			endpoint:    "https://git.example.com/acme/private.git",
			err:         transport.ErrAuthenticationRequired,
			contains:    []string{"GENERIC_VCS_TOKEN", "GIT_USERNAME", "GIT_PASSWORD"},
			notContains: []string{"GITHUB_TOKEN"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := withCredentialsHint(tt.endpoint, nil, fmt.Errorf("cloning: %w", tt.err))
			require.ErrorIs(t, err, tt.err, "the original error must stay in the chain")
			for _, s := range tt.contains {
				assert.Contains(t, err.Error(), s)
			}
			for _, s := range tt.notContains {
				assert.NotContains(t, err.Error(), s)
			}
		})
	}
}

func TestWithCredentialsHintLeavesOtherErrorsAlone(t *testing.T) {
	t.Parallel()

	other := errors.New("connection reset")
	assert.Same(t, other, withCredentialsHint("https://github.com/acme/repo.git", nil, other),
		"a non-auth error must be returned unchanged")

	assert.Same(t, transport.ErrAuthenticationRequired,
		withCredentialsHint("git@github.com:acme/repo.git", nil, transport.ErrAuthenticationRequired),
		"an SSH remote must not get the token hint")

	supplied := httpAuth{&http.BasicAuth{Username: "x-access-token", Password: "rejected"}}
	assert.Same(t, transport.ErrAuthorizationFailed,
		withCredentialsHint("https://github.com/acme/repo.git", supplied, transport.ErrAuthorizationFailed),
		"a remote that rejected supplied credentials must not get the token hint")
}

func TestCredentialsHintDependsOnEnvironment(t *testing.T) {
	realInsteadOfRules := globalInsteadOfRules
	globalInsteadOfRules = func() []*config.URL { return nil }
	t.Cleanup(func() { globalInsteadOfRules = realInsteadOfRules })

	tests := []struct {
		name     string
		env      map[string]string
		url      string
		wantHint string
	}{
		{
			name: "GITHUB_TOKEN set for a GitHub URL omits the hint",
			env:  map[string]string{"GITHUB_TOKEN": "token-1"},
			url:  "https://github.com/acme/private.git",
		},
		{
			name:     "GITHUB_TOKEN set for a GitLab URL hints at GITLAB_TOKEN",
			env:      map[string]string{"GITHUB_TOKEN": "token-1"},
			url:      "https://gitlab.com/acme/private.git",
			wantHint: "GITLAB_TOKEN",
		},
		{
			name: "GITLAB_TOKEN set for a GitLab URL omits the hint",
			env:  map[string]string{"GITLAB_TOKEN": "token-1"},
			url:  "https://gitlab.com/acme/private.git",
		},
		{
			name:     "no credentials set for a GitHub URL hints at GITHUB_TOKEN",
			url:      "https://github.com/acme/private.git",
			wantHint: "GITHUB_TOKEN",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, v := range []string{
				"GITHUB_TOKEN", "GITLAB_TOKEN", "AZURE_DEV_OPS_TOKEN", "BITBUCKET_TOKEN",
				"GENERIC_VCS_TOKEN", "GIT_USERNAME", "GIT_PASSWORD",
			} {
				t.Setenv(v, "")
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			endpoint, auth, err := getAuthForURL(tt.url)
			require.NoError(t, err)

			cloneErr := fmt.Errorf("cloning: %w", transport.ErrAuthenticationRequired)
			got := withCredentialsHint(endpoint, auth, cloneErr)
			if tt.wantHint == "" {
				assert.Same(t, cloneErr, got, "the error must be unchanged when credentials for the host are set")
				return
			}
			require.ErrorIs(t, got, transport.ErrAuthenticationRequired, "the original error must stay in the chain")
			assert.Contains(t, got.Error(), tt.wantHint, "the hint must name the host's token variable")
		})
	}
}
