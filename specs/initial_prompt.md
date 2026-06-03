# FMS - Finance Management Service

I want you to help me build "FMS" a Finance Management Service. The service should handle following tasks:

1. Tracking my income/expenses across multiple financial products e.g multiple current accounts, credit cards etc.
2. Support automatic transaction import from file exports of my bank in csv, xls
3. Support transaction categorization based on categorization rules.
4. Track my overall "net worth" by allowing me to setup my different financial products: debt, investment accounts, mortagesas.
5. Show how money flow into my accounts, between them and then out.
6. Display various financial statistics about my products: cashflow, overall saved cash per month. incoming/outgoing cash.
7. Support of scanning QR codes of recepits and making requests to Financna Sprava to check them and store content of shopepd items.
8. Prompting LLM for financial recommendations based on my current portfolio.
9. Holiday trip expense tracking
10. Detect subscriptions, period of subscription and price, it should also track, if the price for the same subscription increased.
11. Salary tracking

# Technical requriments

FMS should be multi tenant. The way how I envision the model is that FMS will have main SQLite database, where it holds configuration and information about users. Once an user is created each user gets it's own encrypted SQLite database where their financial data lives. On login time the DB gets decrypted by FMS for access.

Of course more detailed technical requriments will be generated later.

The application will be used as PWA on the mobile phone.
# Business logic details of each task.

## Tracking my income/expenses across multiple financial products e.g multiple current accounts, credit cards etc
As an user I want to be able to create different products that I use to make payments. When I create the product I should be asked to give it a name, source bank and product type: current/credit card.

Once the product is created as an user I should be able to manually add transactions to it. It should be basically a ledger. It should display date of the transaction, amount, direction, on what account the transaction was done and where it went and category of the transaction.

Additionally as an user I can upload transaction exports from these accounts from my bank and FMS should be able to parse them and add them to the account. Different banks can have different formants of the transaction exports. It should always verify that an user has submitted correct transaction export and if not sure, it should warn the user.

There should be also a product type loan and mortage that should take how much money was loaned, what's the interest rate and it should calculate the time when the loan gets paid, it should show the monthly payment and also a chart what is interest rate and what is principal and how fast they are being paid. On top of this, the mortage products can get the interest rate changed e.g there is fixaction period, so I should be able to input this information there and we should show the current interest rate and also average interest rate for the mortage. e.g 01.01.2022 - 01.01.2025 0.45% then I add a refix 01.01.2026 - 01.01.2029 - 4%

## Support transaction categorization based on categorization rules.
Each user should be able to maintain their own list of categorization rules. These are lits of categories for incoming and outoging transactions. User can create any category, once the category is created a categorization rule can be created for the category. How this should work is that, if the categorization rule matches with transaction at import time, then the respective category is attached to the transaction. User can define based on what criteria the categorization rule gets build, this can be any field from the imported transaction.

There should be Categorization Wizard which for each product gives you the option to filter for different categories of transactions. In the wizard the user is able to apply categorization rule on each transaction. How I forsee this is that by default, transactions are not categorized, user has to setup the category for the transaction in the Categorization Wizard, this is also the place where the user can create categories. Once the category is created and a categorization rule is applied to the first transaction, the wizard should find similar transactions and categorize them based on the selected category rule.

## Track my overall "net worth" by allowing me to setup my different financial products: debt, investment accounts, mortagesas.
As an user I want to add my mortages, debts and investment porfolios. The module should understand how to calculate intereset rate and break it down for me for each product. Investment portfolios should be more static, where user can just input how much money they invested vs the current value of their portfolio. Property should be also a type of product that can be added. 

All of this data is then taken including the cash on the accounts and net worth is calculated.

## Support of scanning QR codes of recepits and making requests to Financna Sprava to check them and store content of shopepd items.

Every single receipt has QR code which can be scanned, the QR code holds the value which is a payload in the API call: `receiptId` 

As an user I want to be able to scan these receipts and fetch the data of them from financna sprava. Data should be then stored. The scaning of receipts should be done on frontend via my phone camera. Afterwards I should be able to pair the scanned receipt with the transaction on my account. There should be some fuzzy matching going on, so I don't have to search through all the existing transactions.


API call sample:
```
curl 'https://ekasa.financnasprava.sk/mdu/api/v1/opd/receipt/find' \
  -H 'Accept: application/json, text/plain, */*' \
  -H 'Accept-Language: en-GB,en-US;q=0.9,en;q=0.8' \
  -H 'Cache-Control: no-cache' \
  -H 'Connection: keep-alive' \
  -H 'Content-Type: application/json;charset=UTF-8' \
  -H 'User-Agent: FMS' \
  --data-raw '{"receiptId":"O-2295490AB64448A295490AB64468A2C0"}'
``` 
API response:
```
{"returnValue":0,"receipt":{"receiptId":"O-2295490AB64448A295490AB64468A2C0","ico":"35795425","cashRegisterCode":"88820202797670036","issueDate":"09.05.2026 17:41:39","createDate":"09.05.2026 17:41:39","customerId":null,"dic":"2020279767","icDph":"SK2020279767","invoiceNumber":null,"okp":"6805D512-ECC11641-D3991492-D53C9E44-4AE770B1","paragon":false,"paragonNumber":null,"pkp":"kyuF3xd2S1IG5ZLNGqBv+V23GPEEGPZSLkmLtagQkNyBLAOXTW07113QrholrXqweXeP32KKfjEKYzsbjEq2YiQJPz6EQTwGX6g4UGaIy5s8ZPKiBmQ1XZg8lc0/t4y3Sdiy7R8K0wiUL0m4vaM9eNNFChni1SbiFFksPte5R1q0MvhMeDJ8UL1QkwlWKy0//E33azV5Mz2wy0WOhkyM/uLMtjSAkQqw8kSRpKerq+c711PcX0t2fu69Qxv+ujj2f04XS8KWkv70gPt3zCJ3om5GEZh0K9Vql5bG+gG09lt52Fj5BoMdGwpfqW34fHqsjSDDEzWgMMWea5gm6O8Zkw==","receiptNumber":834,"type":"PD","taxBaseBasic":null,"taxBaseReduced":null,"totalPrice":17.1500,"freeTaxAmount":null,"vatAmountBasic":null,"vatAmountReduced":null,"vatRateBasic":null,"vatRateReduced":null,"items":[{"name":"BIGMAC-MC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":6.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"BIG MAC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"NIC NAVIAC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"RAMEN SH.F.-M","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.30,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"PERLIVA V-MC-D","itemType":"K","quantity":1.0000,"vatRate":19.00,"price":1.60,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"ZALOH","itemType":"K","quantity":1.0000,"vatRate":0.00,"price":0.15,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"BIGMAC-MC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":6.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"BIG MAC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"NIC NAVIAC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"VELKE HRANOL-MC","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.00,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"KECUP","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.50,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"V.DZUS POMA-MC","itemType":"K","quantity":1.0000,"vatRate":19.00,"price":2.10,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null},{"name":"KECUP","itemType":"K","quantity":1.0000,"vatRate":5.00,"price":0.50,"sellerId":null,"sellerIdType":null,"specialRegulation":null,"voucherNumber":null}],"organization":{"buildingNumber":null,"country":"Slovensko","dic":"2020279767","icDph":"SK2020279767","ico":"35795425","municipality":"Bratislava - mestská časť Staré Mesto","name":"RESTON s.r.o.","postalCode":"81106","propertyRegistrationNumber":"58","streetName":"Obchodná","vatPayer":true,"manualVatPayer":null},"unit":{"cashRegisterCode":"88820202797670036","buildingNumber":null,"country":"Slovensko","municipality":"Bratislava","postalCode":"82104","propertyRegistrationNumber":"14","streetName":"Ivanská cesta","name":null,"unitType":"STANDARD"},"exemption":false,"vatSummary":[{"vatBase":12.67,"vatAmount":0.63,"vat":{"vatRate":5.00}},{"vatBase":0.15,"vatAmount":0.00,"vat":{"vatRate":0.00}},{"vatBase":3.11,"vatAmount":0.59,"vat":{"vatRate":19.00}}]},"searchIdentification":{"createDate":1778707559303,"bucket":0,"internalReceiptId":"O-2295490AB64448A295490AB64468A2C0","searchUuid":"55d25790-4f12-11f1-b0ca-93426991177f"}
```

## Show how money flow into my accounts, between them and then out.
Between my daily products e.g current account, credit card I want to see a Sankey diagram  how I imagine it that I will have "income" that will flow to my accounts 

## Salary tracking
I want to be able to track a transaction as my salary, then I want to have special Salary view where it displays all my salary transactions and give me break down of how much money I made each year and what is my average salary for the last 6 months from the current month