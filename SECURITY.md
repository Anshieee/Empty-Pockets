# Security Policy

People use Empty Pockets to remove private data before they send a file. Security reports have high priority.

## Supported versions

| Version | Supported |
| --- | --- |
| Latest release | Yes |
| Older releases | No |

## Report a vulnerability

Do not open a public issue.

Use GitHub private vulnerability reporting:

1. Go to the **Security** tab of this repository.
2. Click **Report a vulnerability**.
3. Include:
   - The affected version and OS
   - The steps to reproduce the problem
   - The effect

Do not attach a real private file. Make a small file with invented data that shows the problem. The code in `testdata/gen` can help.

## What happens next

1. We confirm that we received your report.
2. We check the problem and tell you if we accept it.
3. We fix it, release a new version and credit you in the release notes, unless you ask us not to.

Please do not disclose the problem in public until a fix is released.

## Scope

**In scope:**

- Hidden data that is still in a clean copy, when the tool said that it removed it or did not report it
- A damaged or changed original file
- A file that makes the tool crash, hang or use a very large amount of memory or disk
- A private value in an error, in a log or in the output of `pockets check`
- Bypass of the `Host`, `Origin` or session token check of the web page
- Access to the web page from another device on the network

**Out of scope:**

- Malware or other processes that run as your own user account
- Data that people can see in the file, watermarks and camera sensor patterns
- The known limits in [`docs/threat-model.md`](docs/threat-model.md)
