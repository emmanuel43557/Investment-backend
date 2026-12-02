# NOTE ---\_\_----

This message is from me before even writting anyother line of code, some
concepts or block of codes i will be writing manually might have already been
existing as a package and some times i would take longer/uneccessary roads just
so i can practice more in tighter conditions but they would surly work (They
better do!!)

# THE PROJECT OVERVIEW + BLUEPRINT

1. Authentication is Wallet based (MEtamask or WalletConnect -- in the frontend)
2. When some invests or stakes, a crypto based already existing library or
   anyother stuff will pull the crypto from the users wallet to a designated
   wallet and it will be recorded in database investment balance (This will
   probably be second to last time my code will be doing anything crypto based
   everyother thing will be Go based)
3. Every user is in my database, there invested amount in recorded in the DB,
   there earning amount (That is like the interst (Not financially highly
   educated to know whats it's called!!)) and there earned amount is recoreded
   too that way the user can see there total balance (Investment smount + Money
   Earned overtime)
4. my code logic ----- my server will be continously running and doing
   mathematical operations + Occassional CRUD operation. that is, Every minute
   my code will pull users and needed details for mathematical logic to an array
   like structure, then concurrently it will increase the earned amount by the
   earning amount the send the new balance to frontend but wont automatically go
   and perform DB operation to increase balance but instead will hold the
   details in backend array. another minute, it fetches the same detals but this
   time the details of recently cretaed user on the 1 minute time frame to be
   added to the already existing array and repeat the same logic. after hour
   then it will update both the fronted like before + update the DB too with the
   accrued Amounts.

# [] Backend arraylike structure ( Pulls users and there needed details into it) ---> Performs many concurrent logics and add values to many places evry 1 minute (1 minute to be used is the standard time for all users so for example 10:01, 10:02, 10:03 etc it will perform those opeartions) ----> after operation finishes it will send the new balance to frontend for users to view but it wont change DB balance not until after 1 hour to avoid excess usage of DB and likewise to make the project hard for me

5. difficultis to be faced and will be solved too ---- operation performs every
   standard 1 minute, what if an old operation ran till another next 1 minute
   operation how will i perform the new operation but using the newly updated
   value from the old operation? (concurrency meets my local datarace!!). DB
   gets updated every 1 hour, what if server crashes before 1 hour mark? when
   server is back will i start operation will the last updated values from DB?
   or somehow magically get the supposed values for that particular time?
