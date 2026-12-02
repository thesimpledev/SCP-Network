# SCP Foundation AI Console

My kids have always been fascinated by SCPs, so I created this browser-based console application to let them interact with a Foundation AI.

## Features

- Engage in conversations: Ask the AI any question related to SCPs, and it will provide a response.
  
## Deployment

- The application is currently set up to run on AWS services: **S3** and **Lambda**.
- Pushing to `master` deploys through GitHub Actions (`.github/workflows/deploy.yml`): the site is synced to S3 and the Go Lambda in `lambda/` is built for arm64 and deployed.
  
## Prerequisites

Before deploying, make sure to set up the necessary AWS services:

- CloudFront
- Route53
- AWS Secrets
  
_I'm considering writing a detailed tutorial on the complete setup in the near future._

## Live Demo

Experience the SCP Foundation AI in action: [https://securecontainprotect.network/](https://securecontainprotect.network/)


---

**SCP Foundation Game - Copyright Notice**

This game is inspired by and based on the [SCP Foundation Wiki](http://www.scpwiki.com/).

All content derived from the SCP Foundation Wiki is licensed under the [Creative Commons Attribution-ShareAlike 3.0 Unported License](https://creativecommons.org/licenses/by-sa/3.0/). Please refer to the original articles and content on the SCP Foundation Wiki for the source material.

I extend my gratitude to the SCP community and the countless authors and contributors who have shaped this rich universe. Any original content not sourced from the SCP Foundation Wiki is the property of its respective creators. 

Remember, when referencing or building upon the SCP Foundation content or this game, adhere to the stipulations set forth by the Creative Commons License.

---
