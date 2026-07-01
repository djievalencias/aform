PLEASE READ THIS DOCS VERY THOROUGHLY!!!

you needed some prerequisites 

  - ARM64 instance (I recommend t4g.small)
  - Route 53 domain
  - your private key in the project folder (key pair pem)

this project runs on ARM64 so please make sure that you create an ARM64 instance

scripts you need to run first is 
  - deploy.sh (on your local)
  - aformSetup.sh (on your VM)

first, you need to clone the project (aform) to your local. It needs to be on local.

BUT BE WARY!!

before you run deploy.sh, you  need to modify the deploy.sh. change the server to ur VM IP first, and then put your key pair into the project folder. change the KEY variable into your private key

if there's anything wrong with deploy.sh, try to move it into the parent folder (project folder) and then run it from there.

the purpose of this script is to run the project file and then copy the files needed to the server

and if the script runs well and completed successfully, SSH to your VM

in the home, I encourage you to create a new directory called "github"

"mkdir github" 

"cd github"

and then you should clone the scripts into this project using

git clone https://github.com/Teukufazariz/shell

and then cd to shell

before you run the aformSetup.sh, please change the server_name on the line 89 and 115 to your route 53 domain

now run only the aformSetup.sh, using bash aformSetup.sh 

and voila, it should be working perfectly (hopefully).
